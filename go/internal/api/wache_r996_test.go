package api

import (
	"strings"
	"testing"
)

func TestWacheErreichbarR996(t *testing.T) {
	b := wacheBefund{Art: "fehlt-0xab", Titel: "Validator fehlt: fundus"}
	for _, x := range []struct {
		h             uint64
		anders, kennt bool
		soll          string
	}{{1023576, true, true, "Eigene Chain"}, {900, false, true, "holt auf"}, {1142857, false, true, "baut nicht"}, {0, false, false, "baut nicht"}} {
		if r := wacheErreichbar(b, "fundus", x.h, x.anders, x.kennt, 1142857); !strings.Contains(r.Titel, x.soll) || r.Art != b.Art {
			t.Errorf("%+v → %q", x, r.Titel)
		}
	}
	if backupSkip("flugdaten", true) || !backupSkipPfad("flugdaten/spuren/x") || backupSkipPfad("flugdaten/tabellen/x") || !backupSkip("druck-123", true) || backupSkip("db", true) {
		t.Error("Sicherungsumfang")
	}
}
