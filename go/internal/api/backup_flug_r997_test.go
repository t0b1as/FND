package api

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fundus/node/internal/config"
	"github.com/gin-gonic/gin"
)

func TestFlugdatenSicherungR997(t *testing.T) {
	alt, neu := &Server{cfg: &config.Config{DataDir: t.TempDir()}}, &Server{cfg: &config.Config{DataDir: t.TempDir()}}
	leg := func(name, inhalt string) {
		p := alt.flugOrdner(name)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(inhalt), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tag := func(vor int) string { return time.Now().AddDate(0, 0, -vor).Format("20060102") }
	leg("einstellungen.json", `{"tage_behalten":30}`)
	leg("tabellen/jahr-2026.json", `{"abc":{"hex":"abc"}}`)
	leg("tabellen/tag-20261201.json.gz", "gepackt")
	leg("spuren/"+tag(0)+".jsonl.gz", "heute")
	for i := 1; i <= 3; i++ {
		leg("spuren/"+tag(i)+".jsonl.gz", fmt.Sprint("spur", i))
	}
	leg("typbilder/a320.jpg", "bild")
	leg("typbilder/a320.json", "{}")
	_ = os.WriteFile(filepath.Join(alt.cfg.DataDir, "konten.json"), []byte("{}"), 0o600)

	salt := make([]byte, 16)
	key := backupKey("ein-langes-passwort", salt)
	st := backupState{Enabled: true, Salt: base64.StdEncoding.EncodeToString(salt)}
	netz, frei, geladen := map[string][]byte{}, 0, 0
	hoch := func(name string, b []byte) (string, error) {
		geladen++
		h := fmt.Sprintf("h%d", geladen)
		netz[h] = b
		return h, nil
	}
	weg := func(h string) { delete(netz, h); frei++ }
	lauf := func(soll int) {
		t.Helper()
		vor := geladen
		if err := alt.flugSichern(st, key, salt, hoch, weg); err != nil {
			t.Fatal(err)
		}
		if geladen-vor != soll {
			t.Fatalf("%d Pakete hochgeladen, erwartet %d", geladen-vor, soll)
		}
	}
	lauf(4) // drei Tage + ein Bilderpaket, heute nicht
	lauf(0) // unverändert
	leg("typbilder/a320.json", `{"neu":1}`)
	lauf(1)
	if frei != 1 || len(netz) != 4 {
		t.Fatal("abgelöstes Paket nicht freigegeben", frei, len(netz))
	}
	// Ein Fehler beim Hochladen verliert nichts Vorhandenes.
	leg("typbilder/a320.jpg", "bild2")
	if err := alt.flugSichern(st, key, salt, func(string, []byte) (string, error) { return "", errors.New("weg") }, weg); err == nil || len(netz) != 4 {
		t.Fatal("Fehler verschluckt oder altes Paket freigegeben")
	}
	lauf(1)
	// Versehentlich gelöscht: Sicherung bleibt. Durch Aufbewahrung gelöscht: fällt weg.
	_ = os.Remove(alt.flugOrdner("spuren/" + tag(2) + ".jsonl.gz"))
	lauf(0)
	if len(netz) != 4 {
		t.Fatal("Sicherung einer verlorenen Spur aufgegeben")
	}

	// Hauptsicherung einspielen, dann Pakete nachladen.
	b, err := alt.buildBackupArchive()
	if err != nil {
		t.Fatal(err)
	}
	blob, err := backupVerschliessen(key, salt, b)
	if err != nil {
		t.Fatal(err)
	}
	klar, err := backupOpen("ein-langes-passwort", blob)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := extractBackup(klar, filepath.Join(neu.cfg.DataDir, "restore-staging")); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(neu.cfg.DataDir, "restore.pending"), nil, 0o600)
	ApplyStagedRestore(neu.cfg.DataDir, "", nil)
	liest := func(name, soll string) {
		t.Helper()
		if b, _ := os.ReadFile(neu.flugOrdner(name)); string(b) != soll {
			t.Errorf("%s = %q, erwartet %q", name, b, soll)
		}
	}
	liest("tabellen/jahr-2026.json", `{"abc":{"hex":"abc"}}`)
	liest("tabellen/tag-20261201.json.gz", "gepackt")
	liest("spuren/"+tag(1)+".jsonl.gz", "")
	if _, err := os.Stat(filepath.Join(neu.cfg.DataDir, flugNachholen)); err != nil {
		t.Fatal("Merker fehlt")
	}
	holen := func(h string) ([]byte, error) {
		if b, ok := netz[h]; ok {
			return b, nil
		}
		return nil, errors.New("fehlt")
	}
	if fertig, n := neu.flugNachladen(key, func(string) ([]byte, error) { return nil, errors.New("Netz weg") }); fertig || n != 0 {
		t.Fatal("ohne Netz als fertig gemeldet")
	}
	if fertig, n := neu.flugNachladen(key, holen); !fertig || n != 5 {
		t.Fatal("nachgeladen: ", fertig, n)
	}
	for i := 1; i <= 3; i++ {
		liest("spuren/"+tag(i)+".jsonl.gz", fmt.Sprint("spur", i))
	}
	liest("typbilder/a320.jpg", "bild2")

	// Download
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/", nil)
	neu.flugdatenZip(c)
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil || len(z.File) != 8 {
		t.Fatal(err, len(z.File))
	}
}
