package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fundus/node/internal/config"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func TestSeoR967(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	s := &Server{cfg: &config.Config{DataDir: dir}, log: zap.NewNop(), router: gin.New()}
	s.router.GET("/api/v1/seo/datei/:name", s.seoDateiZeigen)
	s.router.POST("/seo", s.seoSpeichern)
	hole := func(name string) (int, string) {
		w := httptest.NewRecorder()
		s.router.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/seo/datei/"+name, nil))
		var d struct{ Inhalt string }
		_ = json.Unmarshal(w.Body.Bytes(), &d)
		return w.Code, d.Inhalt
	}
	setze := func(body string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/seo", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		s.router.ServeHTTP(w, r)
		return w.Code
	}
	// R968: Die Dateien sind für Suchmaschinen – ohne Anmeldung abrufbar.
	if !gateIstLesbar("GET", "/api/v1/seo/datei/BingSiteAuth.xml") || gateIstLesbar("POST", "/api/v1/seo/datei/x") || gateIstLesbar("GET", "/api/v1/admin/seo") {
		t.Fatal("Anmeldesperre: Bestätigungsdatei muss lesbar sein, sonst nichts")
	}
	if c, _ := hole("BingSiteAuth.xml"); c != 404 {
		t.Fatal("Datei ohne Code", c)
	}
	if setze(`{"bing_code":"<script>"}`) != 400 {
		t.Fatal("ungültiger Code angenommen")
	}
	// ganze Datei eingefügt → Code herausgelesen
	if setze(`{"bing_code":"<?xml version=\"1.0\"?><users><user>35511269D96A9EB8E4DB13DA59B8658F</user></users>"}`) != 200 {
		t.Fatal("Code abgelehnt")
	}
	c, inhalt := hole("BingSiteAuth.xml")
	if c != 200 || inhalt != "<?xml version=\"1.0\"?>\n<users>\n\t<user>35511269D96A9EB8E4DB13DA59B8658F</user>\n</users>\n" {
		t.Fatalf("%d %q", c, inhalt)
	}
	if c, inhalt := hole("msvalidate"); c != 200 || inhalt != "35511269D96A9EB8E4DB13DA59B8658F" {
		t.Fatal("Meta-Tag-Code", c, inhalt)
	}
	// IndexNow-Schlüssel: entsteht einmal, bleibt, ist unter <Schlüssel>.txt abrufbar
	key := s.seoSchluessel()
	if !seoKeyRe.MatchString(key) || s.seoSchluessel() != key {
		t.Fatal("Schlüssel", key)
	}
	if c, inhalt := hole(key + ".txt"); c != 200 || inhalt != key {
		t.Fatal("Schlüsseldatei", c, inhalt)
	}
	if c, _ := hole(strings.Repeat("a", 32) + ".txt"); c != 404 {
		t.Fatal("fremder Schlüssel", c)
	}
	if s.seoLesen().BingCode == "" {
		t.Fatal("Bing-Code durch Schlüssel überschrieben")
	}

	// Meldung: ohne öffentliche Adresse nichts senden
	var empfangen map[string]any
	ziel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &empfangen)
		w.WriteHeader(202)
	}))
	defer ziel.Close()
	alt := indexNowZiel
	indexNowZiel = ziel.URL
	defer func() { indexNowZiel = alt }()
	if st, _ := s.indexNowSenden(context.Background(), []string{"/listings/1"}); st != 0 || empfangen != nil {
		t.Fatal("ohne öffentliche Adresse gesendet")
	}
	// mit öffentlicher Adresse
	ms := s.mailer()
	if ms == nil {
		t.Skip("kein Mail-Dienst im Test")
	}
	ms.mu.Lock()
	ms.cfg.BaseURL = "https://fnd.beispiel.de"
	ms.mu.Unlock()
	st, _ := s.indexNowSenden(context.Background(), []string{"/listings/1", "/listings"})
	urls, _ := empfangen["urlList"].([]any)
	if st != 202 || empfangen["host"] != "fnd.beispiel.de" || empfangen["key"] != key ||
		empfangen["keyLocation"] != "https://fnd.beispiel.de/"+key+".txt" || len(urls) != 2 || urls[0] != "https://fnd.beispiel.de/listings/1" {
		t.Fatalf("%d %+v", st, empfangen)
	}
	if l := s.seoLesen().Letzte; l.Status != 202 || l.Anzahl != 2 {
		t.Fatalf("%+v", l)
	}
	// abgeschaltet
	empfangen = nil
	setze(`{"bing_code":"35511269D96A9EB8E4DB13DA59B8658F","indexnow":false}`)
	if st, _ := s.indexNowSenden(context.Background(), []string{"/listings/1"}); st != 0 || empfangen != nil {
		t.Fatal("trotz Abschalten gesendet")
	}
}
