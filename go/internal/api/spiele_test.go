package api

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fundus/node/internal/config"
	gravis "github.com/fundus/node/internal/spiele/gravis/sim"
	"github.com/fundus/node/internal/storage"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func testZip(t *testing.T, dateien map[string]string) string {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, inhalt := range dateien {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Deflate})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(inhalt))
	}
	_ = zw.Close()
	p := filepath.Join(t.TempDir(), "upload.zip")
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSpieleR956(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store, err := storage.New(t.TempDir(), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: &config.Config{DataDir: t.TempDir()}, store: store, log: zap.NewNop(), router: gin.New()}
	s.registerSpiele()

	if id, v := spielIDAus("142ecdd9-gravis-v0.3.0.zip"); id != "gravis" || v != "0.3.0" {
		t.Fatalf("Kennung %q %q", id, v)
	}
	// ZIP wie das Quellpaket: Web-Dateien tief im Baum, dazu Fremdes
	gross := strings.Repeat("abcdefgh", 2000)
	z := testZip(t, map[string]string{
		"gravis/NOTES.md":                  "x",
		"gravis/gravis.exe":                "MZ",
		"gravis/server/main.go":            "package main",
		"gravis/server/web/index.html":     "<html><title>GRAVIS – AG Racing</title><script src=gravis.js></script></html>",
		"gravis/server/web/gravis.js":      gross,
		"gravis/server/web/game.wasm":      gross,
		"gravis/server/web/.geheim.js":     "x",
		"gravis/server/web/api/scores":     "x",
		"gravis/server/web/../../../boese.js": "x",
	})
	m, err := s.spielEinspielen(z, "142ecdd9-gravis-v0.3.0.zip", "")
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "gravis" || m.Version != "0.3.0" || m.Name != "GRAVIS – AG Racing" || m.Dateien != 3 || !m.Bestenliste {
		t.Fatalf("Meta %+v", m)
	}
	web := filepath.Join(s.spielOrdner(), "gravis", "web")
	for _, n := range []string{"gravis.exe", "main.go", ".geheim.js", "boese.js", "NOTES.md"} {
		gefunden := false
		_ = filepath.Walk(s.cfg.DataDir, func(p string, _ os.FileInfo, _ error) error {
			if filepath.Base(p) == n {
				gefunden = true
			}
			return nil
		})
		if gefunden {
			t.Fatalf("%s wurde ausgepackt", n)
		}
	}
	if _, err := os.Stat(filepath.Join(web, "game.wasm.gz")); err != nil {
		t.Fatal("gzip-Fassung fehlt")
	}
	if _, err := s.spielEinspielen(testZip(t, map[string]string{"a.txt": "x"}), "leer.zip", ""); err == nil {
		t.Fatal("ZIP ohne index.html angenommen")
	}

	abruf := func(methode, pfad, body string, kopf map[string]string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(methode, pfad, strings.NewReader(body))
		for k, v := range kopf {
			r.Header.Set(k, v)
		}
		s.router.ServeHTTP(w, r)
		return w
	}
	w := abruf("GET", "/api/v1/spiele/d/gravis/", "", nil)
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox allow-scripts") ||
		strings.Contains(w.Header().Get("Content-Security-Policy"), "allow-same-origin") || w.Header().Get("Access-Control-Allow-Origin") != "*" ||
		!strings.Contains(w.Body.String(), "GRAVIS") {
		t.Fatalf("Startseite %d %v", w.Code, w.Header())
	}
	w = abruf("GET", "/api/v1/spiele/d/gravis/game.wasm", "", map[string]string{"Accept-Encoding": "gzip"})
	if w.Code != 200 || w.Header().Get("Content-Encoding") != "gzip" || w.Header().Get("Content-Type") != "application/wasm" || w.Body.Len() >= len(gross) {
		t.Fatalf("wasm %d %v", w.Code, w.Header())
	}
	w = abruf("GET", "/api/v1/spiele/d/gravis/game.wasm", "", nil)
	if w.Code != 200 || w.Body.String() != gross {
		t.Fatal("wasm ungepackt")
	}
	for _, p := range []string{"/api/v1/spiele/d/gravis/..%2f..%2fmeta.json", "/api/v1/spiele/d/gravis/../meta.json", "/api/v1/spiele/d/gravis/game.wasm.gz", "/api/v1/spiele/d/nix/"} {
		if w := abruf("GET", p, "", nil); w.Code == 200 {
			t.Fatalf("%s ausgeliefert", p)
		}
	}
	if w := abruf("OPTIONS", "/api/v1/spiele/d/gravis/api/score", "", nil); w.Code != 204 || !strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), "Content-Type") {
		t.Fatal("Vorabfrage")
	}

	// Bestenliste: nur mit passendem Replay
	replay, zeit := gravis.BotReplay(0)
	senden := func(name string, z float64, r []byte) *httptest.ResponseRecorder {
		b, _ := json.Marshal(map[string]any{"name": name, "class": 0, "time": z, "replay": base64.StdEncoding.EncodeToString(r)})
		return abruf("POST", "/api/v1/spiele/d/gravis/api/score", string(b), map[string]string{"Content-Type": "application/json"})
	}
	if w := senden("helix", zeit-5, replay); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("geschönte Zeit angenommen: %d", w.Code)
	}
	if w := senden("helix", zeit, replay[:len(replay)/2*3/3-300]); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("abgebrochenes Replay angenommen: %d", w.Code)
	}
	if w := senden("helix", zeit, replay); w.Code != 200 {
		t.Fatalf("echte Zeit abgelehnt: %d %s", w.Code, w.Body.String())
	}
	w = abruf("GET", "/api/v1/spiele/d/gravis/api/scores?class=0", "", nil)
	var liste []spielRekord
	if json.Unmarshal(w.Body.Bytes(), &liste) != nil || len(liste) != 1 || liste[0].Name != "HELIX" || liste[0].Time != zeit || liste[0].Replay != "" {
		t.Fatalf("Liste %s", w.Body.String())
	}
	// Von einem anderen Node: gefälschter Eintrag bleibt draußen, echter kommt an
	rec, _ := store.Get(storage.RecordSpielRekord, liste[0].ID)
	falsch := kopie(rec)
	falsch.ID = spielRekordID("gravis", "1", 0, "BETRUG")
	falsch.Data["name"], falsch.Data["time"] = "BETRUG", 1.0
	_ = store.PutSynced(falsch)
	echt := kopie(rec)
	echt.ID = spielRekordID("gravis", "1", 0, "NACHBAR")
	echt.Data["name"] = "NACHBAR"
	_ = store.PutSynced(echt)
	w = abruf("GET", "/api/v1/spiele/d/gravis/api/scores?class=0", "", nil)
	_ = json.Unmarshal(w.Body.Bytes(), &liste)
	if len(liste) != 2 || strings.Contains(w.Body.String(), "BETRUG") {
		t.Fatalf("Abgleich %s", w.Body.String())
	}
	if !gateIstLesbar("POST", "/api/v1/spiele/d/gravis/api/score") || gateIstLesbar("POST", "/api/v1/admin/spiele") {
		t.Fatal("Zugang")
	}
	// Löschen
	if w := abruf("DELETE", "/api/v1/admin/spiele/gravis", "", nil); w.Code != 200 {
		t.Fatalf("löschen %d", w.Code)
	}
	if w := abruf("GET", "/api/v1/spiele/d/gravis/", "", nil); w.Code != 404 {
		t.Fatal("nach dem Löschen noch da")
	}
}
