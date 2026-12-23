package api

// Flugdaten sichern (R997).
//
// Die Rekordtabellen (Grundlage des Quartetts) und die Einstellungen liegen in
// der täglichen Hauptsicherung. Spuren und Typbilder sind dafür zu groß und
// ändern sich kaum: Sie gehen in Paketen einzeln in den Dateispeicher, jedes nur
// dann, wenn sich sein Inhalt geändert hat. Das Verzeichnis der Pakete
// (flugsicherung.json) steckt in der Hauptsicherung – nach dem Einspielen holt
// der Node die Pakete von selbst nach. Verschlüsselt wie die Hauptsicherung.

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"golang.org/x/crypto/chacha20poly1305"
)

const (
	flugPaketMax     = 64 << 20 // je Paket unverschlüsselt (Arbeitsspeicher)
	flugBilderPakete = 16       // Typbilder verteilt: ein neues Bild ändert nur ein Paket
	flugNachholen    = "flugdaten.nachholen"
)

type flugPaket struct {
	Hash    string   `json:"hash"`
	Stand   string   `json:"stand"` // Namen, Größen und Zeiten der Dateien
	Salt    string   `json:"salt"`  // unter welchem Passwort verschlüsselt
	Dateien []string `json:"dateien"`
	Bytes   int64    `json:"bytes"`
}

type flugSicherung struct {
	Pakete map[string]flugPaket `json:"pakete"`
	Zeit   int64                `json:"zeit,omitempty"`
	Fehler string               `json:"fehler,omitempty"`
}

func (s *Server) flugSicherungPfad() string {
	return filepath.Join(s.cfg.DataDir, "flugsicherung.json")
}

func (s *Server) flugSicherungLesen() flugSicherung {
	var f flugSicherung
	if b, err := os.ReadFile(s.flugSicherungPfad()); err == nil {
		_ = json.Unmarshal(b, &f)
	}
	if f.Pakete == nil {
		f.Pakete = map[string]flugPaket{}
	}
	return f
}

// flugPakete: was zu sichern ist. Die Spur von heute wächst noch und kommt
// morgen dran.
func (s *Server) flugPakete(heute string) map[string][]string {
	p := map[string][]string{}
	spuren, _ := filepath.Glob(filepath.Join(s.flugOrdner("spuren"), "*.jsonl.gz"))
	for _, d := range spuren {
		if tag := strings.TrimSuffix(filepath.Base(d), ".jsonl.gz"); reFlugTag.MatchString(tag) && tag < heute {
			p["spur-"+tag] = []string{"spuren/" + filepath.Base(d)}
		}
	}
	bilder, _ := os.ReadDir(s.typBildOrdner())
	for _, e := range bilder {
		if !e.Type().IsRegular() || strings.HasSuffix(e.Name(), ".tmp") {
			continue
		}
		h := fnv.New32a()
		// Bild und Beschreibung (<name>.jpg/.json) gehören zusammen.
		_, _ = h.Write([]byte(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))))
		n := fmt.Sprintf("bilder-%02d", h.Sum32()%flugBilderPakete)
		p[n] = append(p[n], "typbilder/"+e.Name())
	}
	for _, l := range p {
		sort.Strings(l)
	}
	return p
}

func (s *Server) flugPaketStand(dateien []string) (stand string, summe int64, err error) {
	h := fnv.New128a()
	for _, d := range dateien {
		fi, err := os.Stat(s.flugOrdner(d))
		if err != nil {
			return "", 0, err
		}
		summe += fi.Size()
		fmt.Fprintf(h, "%s|%d|%d\n", d, fi.Size(), fi.ModTime().UnixNano())
	}
	return fmt.Sprintf("%x", h.Sum(nil)), summe, nil
}

func (s *Server) flugPacken(dateien []string) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, d := range dateien {
		b, err := os.ReadFile(s.flugOrdner(d))
		if err != nil {
			return nil, err
		}
		if err := tw.WriteHeader(&tar.Header{Name: d, Mode: 0o644, Size: int64(len(b)), ModTime: time.Now()}); err != nil {
			return nil, err
		}
		if _, err := tw.Write(b); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// flugSichern bringt die Pakete auf Stand. hoch lädt einen Block in den
// Dateispeicher, frei gibt eine abgelöste Fassung auf.
func (s *Server) flugSichern(st backupState, key, salt []byte, hoch func(name string, b []byte) (string, error), frei func(hash string)) error {
	f := s.flugSicherungLesen()
	pakete := s.flugPakete(time.Now().Format("20060102"))
	speichern := func() error { return jsonAtomar(s.flugSicherungPfad(), f, 0o600) }
	namen := make([]string, 0, len(pakete))
	for n := range pakete {
		namen = append(namen, n)
	}
	sort.Strings(namen)
	var erster error
	for _, n := range namen {
		dateien := pakete[n]
		stand, summe, err := s.flugPaketStand(dateien)
		alt, da := f.Pakete[n]
		if err == nil && da && alt.Stand == stand && alt.Salt == st.Salt {
			continue
		}
		if err == nil && summe > flugPaketMax {
			err = fmt.Errorf("%s: %d MB sind zu groß für ein Paket", n, summe>>20)
		}
		var hash string
		if err == nil {
			var roh, blob []byte
			if roh, err = s.flugPacken(dateien); err == nil {
				if blob, err = backupSeal(key, roh, salt); err == nil {
					hash, err = hoch("fundus-flugdaten-"+n+".fndbak", blob)
				}
			}
		}
		if err != nil {
			if erster == nil {
				erster = err
			}
			continue // die übrigen trotzdem
		}
		f.Pakete[n] = flugPaket{Hash: hash, Stand: stand, Salt: st.Salt, Dateien: dateien, Bytes: summe}
		if err := speichern(); err != nil { // nach jedem Paket: ein Abbruch verliert nichts
			return err
		}
		if da && alt.Hash != hash {
			frei(alt.Hash)
		}
	}
	// Spuren, die nach der eingestellten Aufbewahrung gelöscht wurden, auch hier
	// aufgeben. Fehlt eine Datei aus anderem Grund, bleibt ihre Sicherung.
	grenze := "spur-" + time.Now().AddDate(0, 0, -s.flugEinstellungenLesen().TageBehalten).Format("20060102")
	for n, p := range f.Pakete {
		if strings.HasPrefix(n, "spur-") && n < grenze && pakete[n] == nil {
			delete(f.Pakete, n)
			frei(p.Hash)
		}
	}
	f.Fehler = ""
	if erster != nil {
		f.Fehler = erster.Error()
	} else {
		f.Zeit = time.Now().Unix()
	}
	if err := speichern(); err != nil {
		return err
	}
	return erster
}

func backupOeffnenMit(key, blob []byte) ([]byte, error) {
	kopf := len(backupMagic) + 16
	ns := chacha20poly1305.NonceSizeX
	if len(key) != 32 || len(blob) < kopf+ns || string(blob[:len(backupMagic)]) != backupMagic {
		return nil, errors.New("keine Fundus-Sicherung")
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	return aead.Open(nil, blob[kopf:kopf+ns], blob[kopf+ns:], []byte(backupMagic))
}

// flugNachladen holt nach dem Einspielen einer Sicherung fehlende Spuren und
// Bilder. Vorhandenes wird nie überschrieben. true = nichts mehr offen.
func (s *Server) flugNachladen(key []byte, holen func(hash string) ([]byte, error)) (bool, int) {
	f := s.flugSicherungLesen()
	fertig, neu := true, 0
	grenze := "spur-" + time.Now().AddDate(0, 0, -s.flugEinstellungenLesen().TageBehalten).Format("20060102")
	for n, p := range f.Pakete {
		if strings.HasPrefix(n, "spur-") && n < grenze {
			continue
		}
		fehlt := map[string]bool{}
		for _, d := range p.Dateien {
			if _, err := os.Stat(s.flugOrdner(d)); err != nil {
				fehlt[d] = true
			}
		}
		if len(fehlt) == 0 {
			continue
		}
		blob, err := holen(p.Hash)
		if err == nil {
			blob, err = backupOeffnenMit(key, blob)
		}
		var gz *gzip.Reader
		if err == nil {
			gz, err = gzip.NewReader(bytes.NewReader(blob))
		}
		if err != nil {
			fertig = false
			continue
		}
		tr := tar.NewReader(gz)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				fertig = false
				break
			}
			if !fehlt[h.Name] || !filepath.IsLocal(filepath.FromSlash(h.Name)) {
				continue
			}
			ziel := s.flugOrdner(h.Name)
			_ = os.MkdirAll(filepath.Dir(ziel), 0o755)
			b, err := io.ReadAll(tr)
			if err != nil || os.WriteFile(ziel+".tmp", b, 0o644) != nil || os.Rename(ziel+".tmp", ziel) != nil {
				fertig = false
				continue
			}
			neu++
		}
	}
	return fertig, neu
}

// flugNachholenStarten: nur nach einer Wiederherstellung (Merker), bis alles da ist.
func (s *Server) flugNachholenStarten() {
	merker := filepath.Join(s.cfg.DataDir, flugNachholen)
	if _, err := os.Stat(merker); err != nil || s.fileStore == nil {
		return
	}
	key, err := base64.StdEncoding.DecodeString(s.loadBackupState().Key)
	if err != nil || len(key) != 32 {
		return
	}
	go func() {
		defer func() { _ = recover() }()
		for i := 0; i < 48; i++ {
			time.Sleep(2 * time.Minute)
			fertig, neu := s.flugNachladen(key, func(hash string) ([]byte, error) {
				ctx, ab := context.WithTimeout(context.Background(), 10*time.Minute)
				defer ab()
				var b bytes.Buffer
				err := s.fileStore.Download(ctx, hash, &b)
				return b.Bytes(), err
			})
			if s.log != nil && neu > 0 {
				s.log.Info("Flugdaten aus der Sicherung nachgeladen", zap.Int("dateien", neu), zap.Bool("vollstaendig", fertig))
			}
			if fertig {
				_ = os.Remove(merker)
				return
			}
			time.Sleep(28 * time.Minute)
		}
	}()
}

// GET /api/v1/admin/backup/flugdaten.zip – alles auf den eigenen Rechner.
func (s *Server) flugdatenZip(c *gin.Context) {
	wurzel := s.flugOrdner("")
	host, _ := os.Hostname()
	c.Header("Content-Type", "application/zip")
	c.Header("X-Accel-Buffering", "no")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="flugdaten-%s-%s.zip"`, host, time.Now().Format("20060102")))
	c.Status(http.StatusOK)
	z := zip.NewWriter(c.Writer)
	err := filepath.Walk(wurzel, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi == nil || !fi.Mode().IsRegular() || strings.HasSuffix(p, ".tmp") || strings.HasSuffix(p, ".neu") {
			return nil
		}
		rel, _ := filepath.Rel(wurzel, p)
		art := zip.Store // Bilder und .gz sind schon gepackt
		if strings.HasSuffix(p, ".json") {
			art = zip.Deflate
		}
		f, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()
		w, err := z.CreateHeader(&zip.FileHeader{Name: "flugdaten/" + filepath.ToSlash(rel), Method: art, Modified: fi.ModTime()})
		if err != nil {
			return err
		}
		_, err = io.Copy(w, f)
		return err
	})
	if err == nil {
		err = z.Close()
	}
	if err != nil && s.log != nil { // ohne Verzeichnis am Ende meldet jedes Programm das ZIP als unvollständig
		s.log.Warn("Flugdaten-Download abgebrochen", zap.Error(err))
	}
}

// flugSicherungStatus für die Einstellungsseite.
func (s *Server) flugSicherungStatus() gin.H {
	f := s.flugSicherungLesen()
	tage, bilder := 0, 0
	var bytes int64
	for n, p := range f.Pakete {
		bytes += p.Bytes
		if strings.HasPrefix(n, "spur-") {
			tage++
		} else {
			bilder += len(p.Dateien)
		}
	}
	l, _ := filepath.Glob(filepath.Join(s.flugOrdner("tabellen"), "*.json*"))
	return gin.H{"da": len(l) > 0, "zeit": f.Zeit, "fehler": f.Fehler, "tage": tage, "bilder": bilder, "bytes": bytes,
		"tabellen": len(l), "behalten": s.flugEinstellungenLesen().TageBehalten}
}
