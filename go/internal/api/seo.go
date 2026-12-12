package api

// Suchmaschinen (R967): Bestätigung für Bing und IndexNow.
//
//   - Bing Webmaster Tools bestätigt eine Seite über /BingSiteAuth.xml mit
//     einem Code. Der Betreiber trägt den Code in den Einstellungen ein.
//   - IndexNow (Bing, Yandex u. a., nicht Google): Der Node meldet neue,
//     geänderte und gelöschte Angebote selbst. Dazu gehört ein Schlüssel, der
//     unter /<Schlüssel>.txt abrufbar ist – so weist die Seite nach, dass die
//     Meldung von ihr kommt. Der Schlüssel entsteht beim ersten Gebrauch.
//
// Gemeldet wird nur, wenn der Node eine öffentliche https-Adresse hat
// (Einstellungen → E-Mail → Öffentliche Adresse, oder selbst gelernt).

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/fundus/node/internal/storage"
)

type seoDatei struct {
	BingCode    string `json:"bing_code"`
	IndexNowKey string `json:"indexnow_key"`
	IndexNowAus bool   `json:"indexnow_aus"`
	Letzte      struct {
		Zeit    int64  `json:"zeit"`
		Anzahl  int    `json:"anzahl"`
		Status  int    `json:"status"`
		Meldung string `json:"meldung"`
	} `json:"letzte"`
}

var (
	seoMu          sync.Mutex
	seoWarteMu     sync.Mutex
	seoWarte       = map[string]bool{} // Pfade, die noch zu melden sind
	seoTimer       *time.Timer
	seoBingCodeRe  = regexp.MustCompile(`^[0-9A-Fa-f]{16,64}$`)
	seoKeyRe       = regexp.MustCompile(`^[0-9a-f]{32}$`)
	indexNowZiel   = "https://api.indexnow.org/indexnow"
	indexNowClient = &http.Client{Timeout: 20 * time.Second}
)

const indexNowWartezeit = 45 * time.Second // Änderungen sammeln, dann in einem Aufruf melden

func (s *Server) seoPfad() string { return filepath.Join(s.cfg.DataDir, "seo.json") }

func (s *Server) seoLesen() *seoDatei {
	d := &seoDatei{}
	if s.cfg == nil || s.cfg.DataDir == "" {
		return d
	}
	if b, err := os.ReadFile(s.seoPfad()); err == nil {
		_ = json.Unmarshal(b, d)
	}
	return d
}

func (s *Server) seoSchreiben(d *seoDatei) error {
	if s.cfg == nil || s.cfg.DataDir == "" {
		return fmt.Errorf("kein Datenverzeichnis")
	}
	return atomicWriteJSON(s.seoPfad(), d)
}

// seoSchluessel liefert den IndexNow-Schlüssel und legt ihn beim ersten Mal an.
func (s *Server) seoSchluessel() string {
	seoMu.Lock()
	defer seoMu.Unlock()
	d := s.seoLesen()
	if seoKeyRe.MatchString(d.IndexNowKey) {
		return d.IndexNowKey
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	d.IndexNowKey = hex.EncodeToString(b)
	if s.seoSchreiben(d) != nil {
		return ""
	}
	return d.IndexNowKey
}

// seoBasis: öffentliche https-Adresse des Nodes ("" = keine, dann wird nicht gemeldet).
func (s *Server) seoBasis() *url.URL {
	u, err := url.Parse(s.publicLink("/"))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || !strings.Contains(u.Hostname(), ".") {
		return nil
	}
	return u
}

// GET /api/v1/seo/datei/:name – Inhalt der Bestätigungsdateien (öffentlich;
// die Lua-Seite liefert sie unter /BingSiteAuth.xml bzw. /<Schlüssel>.txt aus).
func (s *Server) seoDateiZeigen(c *gin.Context) {
	name := c.Param("name")
	seoMu.Lock()
	d := s.seoLesen()
	seoMu.Unlock()
	switch {
	case name == "msvalidate" && seoBingCodeRe.MatchString(d.BingCode): // R969: für das Meta-Tag im Seitenkopf
		c.JSON(http.StatusOK, gin.H{"typ": "text/plain; charset=utf-8", "inhalt": strings.ToUpper(d.BingCode)})
	case name == "BingSiteAuth.xml" && seoBingCodeRe.MatchString(d.BingCode):
		c.JSON(http.StatusOK, gin.H{"typ": "application/xml; charset=utf-8",
			"inhalt": "<?xml version=\"1.0\"?>\n<users>\n\t<user>" + strings.ToUpper(d.BingCode) + "</user>\n</users>\n"})
	case seoKeyRe.MatchString(d.IndexNowKey) && name == d.IndexNowKey+".txt":
		c.JSON(http.StatusOK, gin.H{"typ": "text/plain; charset=utf-8", "inhalt": d.IndexNowKey})
	default:
		c.JSON(http.StatusNotFound, gin.H{"error": "nicht vorhanden"})
	}
}

// GET /api/v1/admin/seo
func (s *Server) seoZeigen(c *gin.Context) {
	key := s.seoSchluessel()
	seoMu.Lock()
	d := s.seoLesen()
	seoMu.Unlock()
	basis := ""
	if u := s.seoBasis(); u != nil {
		basis = u.Scheme + "://" + u.Host
	}
	c.JSON(http.StatusOK, gin.H{"bing_code": d.BingCode, "indexnow": !d.IndexNowAus, "indexnow_key": key,
		"basis": basis, "letzte": d.Letzte})
}

// POST /api/v1/admin/seo  {bing_code, indexnow}
func (s *Server) seoSpeichern(c *gin.Context) {
	var req struct {
		BingCode string `json:"bing_code"`
		IndexNow *bool  `json:"indexnow"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Eingabe nicht lesbar"})
		return
	}
	code := strings.TrimSpace(req.BingCode)
	// Wer die ganze Datei einfügt, meint den Code darin.
	if m := regexp.MustCompile(`(?i)<user>\s*([0-9a-f]+)\s*</user>`).FindStringSubmatch(code); m != nil {
		code = m[1]
	}
	if code != "" && !seoBingCodeRe.MatchString(code) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Bing-Code: die Zeichenfolge zwischen <user> und </user> aus BingSiteAuth.xml (nur 0–9 und A–F)."})
		return
	}
	seoMu.Lock()
	d := s.seoLesen()
	d.BingCode = strings.ToUpper(code)
	if req.IndexNow != nil {
		d.IndexNowAus = !*req.IndexNow
	}
	err := s.seoSchreiben(d)
	seoMu.Unlock()
	if err != nil {
		s.internalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "bing_code": d.BingCode})
}

// POST /api/v1/admin/seo/indexnow – alle Angebote einmal melden.
func (s *Server) seoAllesMelden(c *gin.Context) {
	if s.seoBasis() == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Der Node kennt seine öffentliche https-Adresse noch nicht (Einstellungen → E-Mail → Öffentliche Adresse)."})
		return
	}
	pfade := []string{"/", "/listings"}
	if s.store != nil {
		if recs, err := s.store.List(storage.RecordListing); err == nil {
			for _, r := range recs {
				if r == nil || r.DeletedAt != nil || r.Data == nil {
					continue
				}
				if k, _ := r.Data["shop_canonical"].(bool); k {
					continue
				}
				pfade = append(pfade, "/listings/"+url.PathEscape(r.ID))
			}
		}
	}
	status, meldung := s.indexNowSenden(c.Request.Context(), pfade)
	if status < 200 || status > 299 {
		c.JSON(http.StatusBadGateway, gin.H{"error": "IndexNow: " + meldung, "status": status})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "anzahl": len(pfade), "status": status})
}

// indexNowAngebot merkt ein eigenes Angebot zum Melden vor (neu, geändert,
// gelöscht). Kehrt sofort zurück; gemeldet wird gesammelt.
func (s *Server) indexNowAngebot(id string) {
	if id == "" || s.cfg == nil || s.cfg.DataDir == "" {
		return
	}
	seoWarteMu.Lock()
	defer seoWarteMu.Unlock()
	if len(seoWarte) >= 10000 {
		return
	}
	seoWarte["/listings/"+url.PathEscape(id)] = true
	if seoTimer == nil {
		seoTimer = time.AfterFunc(indexNowWartezeit, func() {
			defer func() { _ = recover() }()
			seoWarteMu.Lock()
			pfade := make([]string, 0, len(seoWarte)+1)
			for p := range seoWarte {
				pfade = append(pfade, p)
			}
			seoWarte, seoTimer = map[string]bool{}, nil
			seoWarteMu.Unlock()
			sort.Strings(pfade)
			pfade = append(pfade, "/listings")
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			s.indexNowSenden(ctx, pfade)
		})
	}
}

// indexNowSenden meldet die Pfade. Status 0 = nicht gesendet (abgeschaltet,
// keine öffentliche Adresse).
func (s *Server) indexNowSenden(ctx context.Context, pfade []string) (int, string) {
	basis := s.seoBasis()
	if basis == nil || len(pfade) == 0 {
		return 0, "keine öffentliche https-Adresse"
	}
	seoMu.Lock()
	aus := s.seoLesen().IndexNowAus
	seoMu.Unlock()
	if aus {
		return 0, "abgeschaltet"
	}
	key := s.seoSchluessel()
	if key == "" {
		return 0, "kein Schlüssel"
	}
	wurzel := basis.Scheme + "://" + basis.Host
	if len(pfade) > 10000 {
		pfade = pfade[:10000]
	}
	urls := make([]string, len(pfade))
	for i, p := range pfade {
		urls[i] = wurzel + p
	}
	body, _ := json.Marshal(map[string]any{"host": basis.Host, "key": key,
		"keyLocation": wurzel + "/" + key + ".txt", "urlList": urls})
	status, meldung := 0, ""
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, indexNowZiel, bytes.NewReader(body))
	if err == nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		var resp *http.Response
		if resp, err = indexNowClient.Do(req); err == nil {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
			resp.Body.Close()
			status = resp.StatusCode
			switch {
			case status >= 200 && status < 300:
				meldung = "angenommen"
			case status == 403:
				meldung = "Schlüssel nicht bestätigt – ist " + wurzel + "/" + key + ".txt von außen erreichbar?"
			case status == 422:
				meldung = "Adressen passen nicht zur Domain oder zum Schlüssel"
			case status == 429:
				meldung = "zu viele Meldungen – später erneut"
			default:
				meldung = strings.TrimSpace(fmt.Sprintf("HTTP %d %s", status, truncate(string(b), 120)))
			}
		}
	}
	if err != nil {
		meldung = "nicht erreichbar: " + truncate(err.Error(), 160)
	}
	seoMu.Lock()
	d := s.seoLesen()
	d.Letzte.Zeit, d.Letzte.Anzahl, d.Letzte.Status, d.Letzte.Meldung = time.Now().Unix(), len(urls), status, meldung
	_ = s.seoSchreiben(d)
	seoMu.Unlock()
	if s.log != nil {
		s.log.Info("IndexNow", zap.Int("adressen", len(urls)), zap.Int("status", status), zap.String("meldung", meldung))
	}
	return status, meldung
}
