package api

// Spiele (R956).
//
// Der Betreiber lädt ein Spiel als ZIP hoch (Einstellungen → Spiele); der Node
// packt es aus und liefert es unter /api/v1/spiele/d/<id>/ aus – öffentlich,
// auch ohne Anmeldung. Die Seite /spiele zeigt die Liste, /spiele/<id> bettet
// das Spiel ein.
//
// Sicherheit:
//   - Ein Spiel ist fremdes JavaScript. Es läuft abgeschottet (CSP „sandbox“
//     ohne allow-same-origin, zusätzlich im iframe mit sandbox-Attribut): eigene
//     undurchsichtige Herkunft, also kein Zugriff auf Sitzung, Wallet oder die
//     Fundus-API des Besuchers, und keine Verbindungen zu fremden Servern.
//   - Aus dem ZIP kommen nur Web-Dateien (Liste unten) – nichts Ausführbares,
//     keine Pfade nach außen. Auf dem Node läuft kein Code aus dem ZIP.
//   - Bestenlisten gibt es nur für Spiele, deren Prüfer im Node eingebaut ist
//     (bisher GRAVIS): Eine Zeit zählt nur mit dem Replay, das der Node
//     nachfährt. Bestzeiten gehen an alle Nodes; jeder prüft selbst.

import (
	"archive/zip"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	gravis "github.com/fundus/node/internal/spiele/gravis/sim"
	"github.com/fundus/node/internal/storage"
	"github.com/gin-gonic/gin"
)

const (
	spielMaxZip     = 300 << 20 // hochgeladenes ZIP
	spielMaxGesamt  = 600 << 20 // ausgepackt
	spielMaxDatei   = 250 << 20
	spielMaxDateien = 3000
	spielJeKlasse   = 100
	spielTopic      = "fundus.spiele"
)

// spielEndungen: was aus einem ZIP übernommen und ausgeliefert wird.
var spielEndungen = map[string]string{
	".html": "text/html; charset=utf-8", ".htm": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8",
	".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8", ".json": "application/json",
	".wasm": "application/wasm", ".txt": "text/plain; charset=utf-8", ".map": "application/json",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".svg": "image/svg+xml", ".ico": "image/x-icon", ".avif": "image/avif",
	".mp3": "audio/mpeg", ".ogg": "audio/ogg", ".wav": "audio/wav", ".m4a": "audio/mp4", ".opus": "audio/ogg",
	".mp4": "video/mp4", ".webm": "video/webm",
	".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf", ".otf": "font/otf",
	".glb": "model/gltf-binary", ".gltf": "model/gltf+json", ".bin": "application/octet-stream",
	".data": "application/octet-stream", ".pck": "application/octet-stream", ".atlas": "text/plain; charset=utf-8",
	".xml": "application/xml", ".csv": "text/csv; charset=utf-8", ".obj": "text/plain; charset=utf-8", ".mtl": "text/plain; charset=utf-8",
}

// spielPackbar: wird beim Einspielen zusätzlich gzip-gepackt abgelegt.
var spielPackbar = map[string]bool{".html": true, ".htm": true, ".css": true, ".js": true, ".mjs": true, ".json": true,
	".wasm": true, ".svg": true, ".txt": true, ".map": true, ".data": true, ".pck": true, ".gltf": true, ".obj": true, ".xml": true}

var (
	reSpielID      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,31}$`)
	reSpielFassung = regexp.MustCompile(`[-_ ]v?(\d+(?:\.\d+){1,3})$`)
	reSpielTitel   = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
)

type spielMeta struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Version       string `json:"version,omitempty"`
	Beschreibung  string `json:"beschreibung,omitempty"`
	Start         string `json:"start"` // Einstiegsseite, meist index.html
	Dateien       int    `json:"dateien"`
	Groesse       int64  `json:"groesse"`
	Uebersprungen int    `json:"uebersprungen,omitempty"` // Dateien mit nicht erlaubter Endung
	Installiert   int64  `json:"installiert"`
	Bestenliste   bool   `json:"bestenliste"` // Prüfer im Node vorhanden
}

// spielPruefer: fährt ein Replay nach. Nur damit gibt es eine Bestenliste.
type spielPruefer struct {
	Physik    string // Fassung der Simulation – Teil der Kennung, alte Zeiten bleiben getrennt
	Klassen   int
	Pruefen   func(klasse int, replay []byte) (zeit float64, ok bool)
	Name      func(string) string
	MaxReplay int
}

var spielPrueferListe = map[string]spielPruefer{
	"gravis": {Physik: "1", Klassen: len(gravis.Classes), Pruefen: gravis.VerifyReplay, Name: gravisName, MaxReplay: gravis.MaxReplayBytes},
}

// gravisName: A–Z, 0–9, Leerzeichen, - und _, höchstens 12 Zeichen (wie im Spiel).
func gravisName(n string) string {
	var b strings.Builder
	for _, c := range strings.ToUpper(strings.TrimSpace(n)) {
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == ' ' || c == '-' || c == '_' {
			b.WriteRune(c)
		}
		if b.Len() >= 12 {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

var spielMu sync.Mutex // Einspielen/Löschen

func (s *Server) spielOrdner() string { return filepath.Join(s.cfg.DataDir, "spiele") }

func (s *Server) spielMetaLesen(id string) *spielMeta {
	if !reSpielID.MatchString(id) {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(s.spielOrdner(), id, "meta.json"))
	if err != nil {
		return nil
	}
	var m spielMeta
	if json.Unmarshal(b, &m) != nil || m.ID != id {
		return nil
	}
	_, m.Bestenliste = spielPrueferListe[id]
	return &m
}

func (s *Server) spielListe() []*spielMeta {
	aus := []*spielMeta{}
	es, _ := os.ReadDir(s.spielOrdner())
	for _, e := range es {
		if e.IsDir() {
			if m := s.spielMetaLesen(e.Name()); m != nil {
				aus = append(aus, m)
			}
		}
	}
	sort.Slice(aus, func(i, j int) bool { return strings.ToLower(aus[i].Name) < strings.ToLower(aus[j].Name) })
	return aus
}

func (s *Server) registerSpiele() {
	if s.cfg == nil || s.cfg.DataDir == "" {
		return
	}
	g := s.router.Group("/api/v1/spiele")
	g.GET("", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"spiele": s.spielListe()}) })
	g.Any("/d/:id/*pfad", s.spielAusliefern)
	a := s.router.Group("/api/v1/admin/spiele")
	a.Use(s.adminAuthMiddleware())
	a.POST("", s.spielHochladen)
	a.DELETE("/:id", s.spielLoeschen)
	if s.store != nil {
		s.store.SetValidator(storage.RecordSpielRekord, s.spielRekordPruefen)
	}
}

// ── Einspielen ───────────────────────────────────────────────────────────────

// spielIDAus: Kennung aus einem Namen („GRAVIS v0.3.0.zip“ → gravis, 0.3.0).
func spielIDAus(name string) (id, fassung string) {
	n := strings.TrimSuffix(strings.ToLower(filepath.Base(name)), ".zip")
	// Zufallsvorsatz von Uploads („142ecdd9-gravis-v0.3.0“) nicht mitnehmen
	if m := regexp.MustCompile(`^[0-9a-f]{8}-(.+)$`).FindStringSubmatch(n); m != nil {
		n = m[1]
	}
	if m := reSpielFassung.FindStringSubmatch(n); m != nil {
		fassung = m[1]
		n = strings.TrimSuffix(n, m[0])
	}
	n = strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(n, "-"), "-")
	if len(n) > 32 {
		n = strings.Trim(n[:32], "-")
	}
	return n, fassung
}

type spielFehler struct{ text string }

func (e spielFehler) Error() string { return e.text }

// spielEinspielen packt das ZIP aus. name ist der Dateiname des Uploads.
func (s *Server) spielEinspielen(zipPfad, name, wunschID string) (*spielMeta, error) {
	zr, err := zip.OpenReader(zipPfad)
	if err != nil {
		return nil, spielFehler{"Die Datei ist kein lesbares ZIP."}
	}
	defer zr.Close()
	if len(zr.File) > 20000 {
		return nil, spielFehler{"Zu viele Einträge im ZIP."}
	}
	sauber := func(n string) string { return path.Clean("/" + strings.ReplaceAll(n, "\\", "/"))[1:] }
	// Wurzel: Ordner der spiel.json, sonst der am wenigsten tief liegenden index.html
	wurzel, gefunden, tiefe := "", false, 1<<30
	var manifest *zip.File
	for _, f := range zr.File {
		n := sauber(f.Name)
		if f.FileInfo().IsDir() || strings.Contains(n, "__MACOSX/") {
			continue
		}
		b := strings.ToLower(path.Base(n))
		t := strings.Count(n, "/")
		if b == "spiel.json" && (manifest == nil || t < strings.Count(sauber(manifest.Name), "/")) {
			manifest = f
		}
		if b == "index.html" && manifest == nil && t < tiefe {
			wurzel, gefunden, tiefe = path.Dir(n), true, t
		}
	}
	meta := &spielMeta{Start: "index.html", Installiert: time.Now().Unix()}
	if manifest != nil {
		wurzel, gefunden = path.Dir(sauber(manifest.Name)), true
		if rc, err := manifest.Open(); err == nil {
			b, _ := io.ReadAll(io.LimitReader(rc, 64<<10))
			rc.Close()
			var m struct {
				ID, Name, Version, Beschreibung, Start, Web string
			}
			if json.Unmarshal(b, &m) != nil {
				return nil, spielFehler{"spiel.json ist nicht lesbar."}
			}
			meta.ID, meta.Name, meta.Version, meta.Beschreibung = strings.ToLower(strings.TrimSpace(m.ID)), strings.TrimSpace(m.Name), strings.TrimSpace(m.Version), strings.TrimSpace(m.Beschreibung)
			if m.Start != "" {
				meta.Start = sauber(m.Start)
			}
			if m.Web != "" { // Web-Dateien in einem Unterordner
				wurzel = path.Join(wurzel, sauber(m.Web))
			}
		}
	}
	if !gefunden {
		return nil, spielFehler{"Im ZIP fehlt eine index.html (oder eine spiel.json)."}
	}
	if wurzel == "." {
		wurzel = ""
	}
	idName, fassung := spielIDAus(name)
	if wunschID != "" {
		meta.ID = strings.ToLower(strings.TrimSpace(wunschID))
	}
	if meta.ID == "" {
		meta.ID = idName
	}
	if meta.Version == "" {
		meta.Version = fassung
	}
	if !reSpielID.MatchString(meta.ID) {
		return nil, spielFehler{"Kennung des Spiels ungültig (a–z, 0–9, Bindestrich; 2–32 Zeichen): „" + meta.ID + "“"}
	}
	if len(meta.Name) > 60 || len(meta.Version) > 24 || len(meta.Beschreibung) > 400 {
		return nil, spielFehler{"Name, Version oder Beschreibung in spiel.json zu lang."}
	}

	spielMu.Lock()
	defer spielMu.Unlock()
	if err := os.MkdirAll(s.spielOrdner(), 0o755); err != nil {
		return nil, err
	}
	neu := filepath.Join(s.spielOrdner(), ".neu-"+meta.ID)
	_ = os.RemoveAll(neu)
	web := filepath.Join(neu, "web")
	if err := os.MkdirAll(web, 0o755); err != nil {
		return nil, err
	}
	fertig := false
	defer func() {
		if !fertig {
			_ = os.RemoveAll(neu)
		}
	}()
	vor := wurzel
	if vor != "" {
		vor += "/"
	}
	for _, f := range zr.File {
		n := sauber(f.Name)
		if f.FileInfo().IsDir() || !f.Mode().IsRegular() || !strings.HasPrefix(n, vor) || strings.Contains(n, "__MACOSX/") {
			continue
		}
		rel := strings.TrimPrefix(n, vor)
		if rel == "" || strings.EqualFold(rel, "spiel.json") {
			continue
		}
		// keine versteckten Dateien; „api/“ gehört der Bestenliste
		verboten := strings.HasPrefix(rel, "api/")
		for _, teil := range strings.Split(rel, "/") {
			if strings.HasPrefix(teil, ".") {
				verboten = true
			}
		}
		if _, ok := spielEndungen[strings.ToLower(path.Ext(rel))]; !ok || verboten || len(rel) > 240 {
			meta.Uebersprungen++
			continue
		}
		if f.UncompressedSize64 > spielMaxDatei {
			return nil, spielFehler{"Datei zu groß: " + rel}
		}
		meta.Dateien++
		if meta.Dateien > spielMaxDateien {
			return nil, spielFehler{"Zu viele Dateien im Spiel."}
		}
		ziel := filepath.Join(web, filepath.FromSlash(rel))
		if !strings.HasPrefix(ziel, web+string(os.PathSeparator)) {
			return nil, spielFehler{"Ungültiger Pfad im ZIP: " + rel}
		}
		if err := os.MkdirAll(filepath.Dir(ziel), 0o755); err != nil {
			return nil, err
		}
		n64, err := spielDateiSchreiben(f, ziel, spielMaxGesamt-meta.Groesse)
		if err != nil {
			return nil, err
		}
		meta.Groesse += n64
	}
	start := filepath.Join(web, filepath.FromSlash(meta.Start))
	if fi, err := os.Stat(start); err != nil || !fi.Mode().IsRegular() {
		return nil, spielFehler{"Einstiegsseite fehlt: " + meta.Start}
	}
	if meta.Name == "" {
		if b, err := os.ReadFile(start); err == nil {
			if m := reSpielTitel.FindSubmatch(b[:min(len(b), 16<<10)]); m != nil {
				meta.Name = strings.TrimSpace(strings.Join(strings.Fields(string(m[1])), " "))
			}
		}
		if meta.Name == "" || len(meta.Name) > 60 {
			meta.Name = strings.ToUpper(meta.ID[:1]) + meta.ID[1:]
		}
	}
	if err := jsonAtomar(filepath.Join(neu, "meta.json"), meta, 0o644); err != nil {
		return nil, err
	}
	// Tauschen: alte Fassung erst weg, wenn die neue vollständig liegt.
	ziel, alt := filepath.Join(s.spielOrdner(), meta.ID), filepath.Join(s.spielOrdner(), ".alt-"+meta.ID)
	_ = os.RemoveAll(alt)
	if _, err := os.Stat(ziel); err == nil {
		if err := os.Rename(ziel, alt); err != nil {
			return nil, err
		}
	}
	if err := os.Rename(neu, ziel); err != nil {
		_ = os.Rename(alt, ziel)
		return nil, err
	}
	fertig = true
	_ = os.RemoveAll(alt)
	_, meta.Bestenliste = spielPrueferListe[meta.ID]
	return meta, nil
}

// spielDateiSchreiben packt eine Datei aus (mit Obergrenze – die Größenangabe
// im ZIP kann gelogen sein) und legt für Text/wasm eine gzip-Fassung daneben.
func spielDateiSchreiben(f *zip.File, ziel string, rest int64) (int64, error) {
	rc, err := f.Open()
	if err != nil {
		return 0, spielFehler{"ZIP beschädigt: " + f.Name}
	}
	defer rc.Close()
	aus, err := os.OpenFile(ziel, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, err
	}
	grenze := int64(spielMaxDatei)
	if rest < grenze {
		grenze = rest
	}
	n, err := io.Copy(aus, io.LimitReader(rc, grenze+1))
	if cerr := aus.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return 0, spielFehler{"ZIP beschädigt: " + f.Name}
	}
	if n > grenze {
		return 0, spielFehler{"Das Spiel ist ausgepackt zu groß."}
	}
	if spielPackbar[strings.ToLower(filepath.Ext(ziel))] && n > 1024 {
		if ein, err := os.Open(ziel); err == nil {
			if gz, err := os.OpenFile(ziel+".gz", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); err == nil {
				zw, _ := gzip.NewWriterLevel(gz, gzip.BestCompression)
				_, e1 := io.Copy(zw, ein)
				e2 := zw.Close()
				e3 := gz.Close()
				if fi, _ := os.Stat(ziel + ".gz"); e1 != nil || e2 != nil || e3 != nil || fi == nil || fi.Size() >= n*9/10 {
					_ = os.Remove(ziel + ".gz") // lohnt nicht
				}
			}
			ein.Close()
		}
	}
	return n, nil
}

// POST /api/v1/admin/spiele (multipart: datei, optional id)
func (s *Server) spielHochladen(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, spielMaxZip+(1<<20))
	fh, err := c.FormFile("datei")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ZIP-Datei fehlt oder ist größer als 300 MB."})
		return
	}
	if err := os.MkdirAll(s.spielOrdner(), 0o755); err != nil {
		s.internalError(c, err)
		return
	}
	tmp, err := os.CreateTemp(s.spielOrdner(), ".upload-*.zip")
	if err != nil {
		s.internalError(c, err)
		return
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if err := c.SaveUploadedFile(fh, tmp.Name()); err != nil {
		s.internalError(c, err)
		return
	}
	meta, err := s.spielEinspielen(tmp.Name(), fh.Filename, c.PostForm("id"))
	if err != nil {
		var sf spielFehler
		if errors.As(err, &sf) {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": sf.text})
			return
		}
		s.internalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "spiel": meta})
}

// DELETE /api/v1/admin/spiele/:id – Spiel entfernen (Bestzeiten bleiben im Netz).
func (s *Server) spielLoeschen(c *gin.Context) {
	id := c.Param("id")
	if s.spielMetaLesen(id) == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Spiel nicht gefunden."})
		return
	}
	spielMu.Lock()
	err := os.RemoveAll(filepath.Join(s.spielOrdner(), id))
	spielMu.Unlock()
	if err != nil {
		s.internalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// ── Ausliefern ───────────────────────────────────────────────────────────────

func spielKopf(c *gin.Context) {
	h := c.Writer.Header()
	host := c.Request.Host
	quelle := "'self' http://" + host + " https://" + host
	// sandbox ohne allow-same-origin: Das Spiel bekommt eine eigene, undurch-
	// sichtige Herkunft – kein Zugriff auf Cookies, Sitzung oder die Fundus-API.
	// Darum brauchen seine eigenen Abrufe (fetch von game.wasm, Bestenliste) CORS.
	h.Set("Content-Security-Policy", "sandbox allow-scripts allow-pointer-lock; "+
		"default-src "+quelle+" data: blob:; "+
		"script-src "+quelle+" 'unsafe-inline' 'wasm-unsafe-eval' blob:; "+
		"style-src "+quelle+" 'unsafe-inline'; worker-src "+quelle+" blob:; "+
		"frame-ancestors "+quelle+"; form-action 'none'; base-uri 'none'")
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Cross-Origin-Resource-Policy", "cross-origin")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
}

// ANY /api/v1/spiele/d/:id/*pfad
func (s *Server) spielAusliefern(c *gin.Context) {
	id, pfad := c.Param("id"), strings.TrimPrefix(c.Param("pfad"), "/")
	spielKopf(c)
	if c.Request.Method == http.MethodOptions { // Vorabfrage (Herkunft „null“)
		c.Header("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type")
		c.Header("Access-Control-Max-Age", "86400")
		c.Status(http.StatusNoContent)
		return
	}
	meta := s.spielMetaLesen(id)
	if meta == nil {
		c.String(http.StatusNotFound, "Spiel nicht gefunden")
		return
	}
	if strings.HasPrefix(pfad, "api/") {
		s.spielAPI(c, meta, strings.TrimPrefix(pfad, "api/"))
		return
	}
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		c.Status(http.StatusMethodNotAllowed)
		return
	}
	if pfad == "" {
		pfad = meta.Start
	}
	rel := path.Clean("/" + pfad)[1:]
	typ, ok := spielEndungen[strings.ToLower(path.Ext(rel))]
	web := filepath.Join(s.spielOrdner(), id, "web")
	datei := filepath.Join(web, filepath.FromSlash(rel))
	if !ok || !strings.HasPrefix(datei, web+string(os.PathSeparator)) {
		c.Status(http.StatusNotFound)
		return
	}
	fi, err := os.Stat(datei)
	if err != nil || !fi.Mode().IsRegular() {
		c.Status(http.StatusNotFound)
		return
	}
	etag := fmt.Sprintf(`"%x-%x"`, fi.ModTime().Unix(), fi.Size())
	c.Header("ETag", etag)
	c.Header("Cache-Control", "public, max-age=300")
	c.Header("Vary", "Accept-Encoding")
	c.Header("Content-Type", typ)
	if c.GetHeader("If-None-Match") == etag {
		c.Status(http.StatusNotModified)
		return
	}
	if strings.Contains(c.GetHeader("Accept-Encoding"), "gzip") && c.GetHeader("Range") == "" {
		if gi, err := os.Stat(datei + ".gz"); err == nil && gi.Mode().IsRegular() {
			f, err := os.Open(datei + ".gz")
			if err == nil {
				defer f.Close()
				c.Header("Content-Encoding", "gzip")
				c.Header("Content-Length", strconv.FormatInt(gi.Size(), 10))
				c.Status(http.StatusOK)
				if c.Request.Method != http.MethodHead {
					_, _ = io.Copy(c.Writer, f)
				}
				return
			}
		}
	}
	f, err := os.Open(datei)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	defer f.Close()
	http.ServeContent(c.Writer, c.Request, "", time.Time{}, f) // Range für Audio/Video
}

// ── Bestenliste ──────────────────────────────────────────────────────────────

type spielRekord struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Class  int     `json:"class"`
	Time   float64 `json:"time"`
	TS     int64   `json:"ts"`
	Replay string  `json:"replay,omitempty"`
}

func spielRekordID(spiel, physik string, klasse int, name string) string {
	return "spiel:" + spiel + "@" + physik + ":" + strconv.Itoa(klasse) + ":" + name
}

func recZahl(r *storage.Record, k string) (float64, bool) {
	if r == nil || r.Data == nil {
		return 0, false
	}
	switch v := r.Data[k].(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	}
	return 0, false
}

// spielRekordPruefen: Prüfer für jeden Schreibweg – eigener Eintrag, Gossip,
// Abgleich mit Peers. Das Replay wird nachgefahren; die Zeit muss stimmen und
// besser sein als die vorhandene desselben Namens.
func (s *Server) spielRekordPruefen(neu, alt *storage.Record) bool {
	spiel, name, replay := recText(neu, "spiel"), recText(neu, "name"), recText(neu, "replay")
	p, ok := spielPrueferListe[spiel]
	kl, ok1 := recZahl(neu, "class")
	zeit, ok2 := recZahl(neu, "time")
	ts, ok3 := recZahl(neu, "ts")
	klasse := int(kl)
	if !ok || !ok1 || !ok2 || !ok3 || float64(klasse) != kl || klasse < 0 || klasse >= p.Klassen ||
		math.IsNaN(zeit) || math.IsInf(zeit, 0) || zeit <= 0 || ts <= 0 || ts > float64(time.Now().Unix()+600) {
		return false
	}
	if name == "" || name != p.Name(name) || recText(neu, "physik") != p.Physik || neu.ID != spielRekordID(spiel, p.Physik, klasse, name) {
		return false
	}
	if alt != nil && alt.DeletedAt == nil {
		if az, ok := recZahl(alt, "time"); ok && az <= zeit {
			return false // nur eine Verbesserung ersetzt den Eintrag
		}
	}
	if len(replay) > p.MaxReplay*4/3+4 {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(replay)
	if err != nil {
		return false
	}
	// Voll? Dann nur, was unter die besten kommt (vor dem teuren Nachfahren).
	if alt == nil && s.store != nil {
		if l := s.spielRekorde(spiel, p.Physik, klasse); len(l) >= spielJeKlasse && zeit >= l[spielJeKlasse-1].Time {
			return false
		}
	}
	t, fertig := p.Pruefen(klasse, raw)
	// Die Simulation rechnet überall bitgleich (TestBitgleich) – Spielraum nur
	// für die Zahlendarstellung unterwegs.
	return fertig && math.Abs(t-zeit) <= 1e-6
}

// spielRekorde: Einträge einer Klasse, beste zuerst (mit Replay).
func (s *Server) spielRekorde(spiel, physik string, klasse int) []spielRekord {
	recs, err := s.store.ListPrefix(storage.RecordSpielRekord, "spiel:"+spiel+"@"+physik+":"+strconv.Itoa(klasse)+":")
	if err != nil {
		return nil
	}
	aus := make([]spielRekord, 0, len(recs))
	for _, r := range recs {
		if r == nil || r.DeletedAt != nil || r.Data == nil {
			continue
		}
		zeit, _ := recZahl(r, "time")
		ts, _ := recZahl(r, "ts")
		aus = append(aus, spielRekord{ID: r.ID, Name: recText(r, "name"), Class: klasse, Time: zeit, TS: int64(ts), Replay: recText(r, "replay")})
	}
	sort.Slice(aus, func(i, j int) bool {
		if aus[i].Time != aus[j].Time {
			return aus[i].Time < aus[j].Time
		}
		if aus[i].TS != aus[j].TS {
			return aus[i].TS < aus[j].TS
		}
		return aus[i].ID < aus[j].ID
	})
	return aus
}

// spielAPI: GET scores?class=N · POST score {name, class, time, replay}
func (s *Server) spielAPI(c *gin.Context, meta *spielMeta, was string) {
	p, ok := spielPrueferListe[meta.ID]
	if !ok || s.store == nil {
		c.String(http.StatusNotFound, "Dieses Spiel hat keine Bestenliste.")
		return
	}
	c.Header("Cache-Control", "no-store")
	switch {
	case was == "scores" && c.Request.Method == http.MethodGet:
		klasse, _ := strconv.Atoi(c.Query("class"))
		l := s.spielRekorde(meta.ID, p.Physik, klasse)
		// Überzählige (mehr als 100 je Klasse) wegräumen
		for i := spielJeKlasse; i < len(l); i++ {
			_ = s.store.HardDelete(storage.RecordSpielRekord, l[i].ID)
		}
		if len(l) > 10 {
			l = l[:10]
		}
		aus := make([]spielRekord, 0, len(l))
		for _, r := range l {
			r.Replay = ""
			aus = append(aus, r)
		}
		c.JSON(http.StatusOK, aus)
	case was == "score" && c.Request.Method == http.MethodPost:
		if !extRateAllow("spiel:"+clientIP(c), 12) {
			c.String(http.StatusTooManyRequests, "zu viele Anfragen")
			return
		}
		var in spielRekord
		if json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 96<<10)).Decode(&in) != nil {
			c.String(http.StatusBadRequest, "ungültige Anfrage")
			return
		}
		name := p.Name(in.Name)
		if name == "" {
			c.String(http.StatusUnprocessableEntity, "ungültiger Name")
			return
		}
		jetzt := time.Now()
		rec := &storage.Record{ID: spielRekordID(meta.ID, p.Physik, in.Class, name), Type: storage.RecordSpielRekord, CreatedAt: jetzt, UpdatedAt: jetzt,
			Data: map[string]any{"spiel": meta.ID, "physik": p.Physik, "name": name, "class": float64(in.Class), "time": in.Time, "ts": float64(jetzt.Unix()), "replay": in.Replay}}
		if alt, _ := s.store.Get(storage.RecordSpielRekord, rec.ID); alt != nil && alt.DeletedAt == nil {
			if az, ok := recZahl(alt, "time"); ok && az <= in.Time {
				// eigene Bestzeit nicht verbessert – kein Fehler
				c.JSON(http.StatusOK, spielRekord{ID: alt.ID, Name: name, Class: in.Class, Time: az})
				return
			}
		}
		if err := s.store.Put(rec); err != nil {
			if errors.Is(err, storage.ErrAbgelehnt) {
				c.String(http.StatusUnprocessableEntity, "Zeit passt nicht zum Replay oder reicht nicht für die Bestenliste")
				return
			}
			c.String(http.StatusInternalServerError, "Speichern fehlgeschlagen")
			return
		}
		if s.node != nil {
			if raw, err := json.Marshal(rec); err == nil {
				_ = s.node.Publish(c.Request.Context(), spielTopic, raw)
			}
		}
		c.JSON(http.StatusOK, spielRekord{ID: rec.ID, Name: name, Class: in.Class, Time: in.Time, TS: jetzt.Unix()})
	default:
		c.Status(http.StatusNotFound)
	}
}
