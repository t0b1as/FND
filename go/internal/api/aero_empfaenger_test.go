package api

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fundus/node/internal/config"
)

// R949: Empfänger nach dem Neustart wieder anstoßen.
func TestFlugEmpfaengerAnstossen(t *testing.T) {
	s := &Server{cfg: &config.Config{DataDir: t.TempDir()}}
	pfad := filepath.Join(s.cfg.DataDir, "funk-modus")
	if err := s.flugEmpfaengerAnstossen(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(pfad); string(b) != "adsb\n" {
		t.Fatalf("ohne Moduswahl: %q", b)
	}
	_ = os.WriteFile(pfad, []byte("vdl2\n"), 0o664)
	if err := s.flugEmpfaengerAnstossen(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(pfad); string(b) != "vdl2\n" {
		t.Fatalf("Moduswahl verändert: %q", b)
	}
	if s.flugEmpfaengerErwartet() {
		t.Error("im Modus vdl2 erwartet die Aufzeichnung keine Flugdaten")
	}
}
