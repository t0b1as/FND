package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fundus/node/internal/config"
)

// R987: Eine zu große Sicherung wird gar nicht erst begonnen, und die
// Meldung nennt, was den Platz braucht.
func TestSicherungUmfangR987(t *testing.T) {
	dir := t.TempDir()
	s := &Server{cfg: &config.Config{DataDir: dir}}
	_ = os.WriteFile(filepath.Join(dir, "konten.json"), []byte("{}"), 0o600)
	_ = os.MkdirAll(filepath.Join(dir, "diagnose"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "diagnose", "speicher-1.pprof"), make([]byte, 4096), 0o600)
	if _, err := s.buildBackupArchive(); err != nil {
		t.Fatalf("kleine Sicherung: %v", err)
	}
	if summe, _ := s.backupUmfang(); summe != 2 {
		t.Fatalf("Messdaten werden mitgesichert: %d Bytes", summe)
	}
	// Große Datei ohne Inhalt (belegt keinen Platz auf der Platte).
	_ = os.MkdirAll(filepath.Join(dir, "messdaten"), 0o700)
	f, err := os.Create(filepath.Join(dir, "messdaten", "gross.bin"))
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Truncate(backupMaxBytes + 1<<20)
	_ = f.Close()
	_, err = s.buildBackupArchive()
	if err == nil || !strings.Contains(err.Error(), "nicht begonnen") || !strings.Contains(err.Error(), "messdaten 401 MB") {
		t.Fatalf("Meldung: %v", err)
	}
}
