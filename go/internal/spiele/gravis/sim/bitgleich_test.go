package sim

import (
	"crypto/sha256"
	"fmt"
	"testing"
)

// TestBitgleich: Die Simulation muss auf jeder Architektur Schritt für Schritt
// dieselben Bits liefern wie im Browser (wasm) – nur dann lässt sich ein
// Replay auf dem Pi exakt nachfahren. Die Sollwerte stammen aus dem
// unveränderten GRAVIS v0.3.0, als wasm unter Node ausgeführt; geprüft auf
// amd64, arm64 und arm (R956).
func TestBitgleich(t *testing.T) {
	soll := []struct {
		zeit    string
		schritt int
		zustand string
	}{
		{"120.6750000000421", 14481, "bb84fe3a092e"},
		{"113.34166666670293", 13601, "4b5dea2b1af0"},
		{"99.383333333358493", 11926, "894735e7780a"},
	}
	for c := range Classes {
		r, z := BotReplay(c)
		v, ok := VerifyReplay(c, r)
		g := NewGame()
		g.Class = c
		g.Reset()
		g.State = Racing
		h := sha256.New()
		n := 0
		for i := 0; i < len(r) && !g.Player.Finished; i += 3 {
			in := DecodeInput(r[i])
			for k := 0; k < int(r[i+1])|int(r[i+2])<<8 && !g.Player.Finished; k++ {
				g.Update(H, in)
				g.Events = g.Events[:0]
				n++
				fmt.Fprintf(h, "%x|%x|", g.Player.Dist, g.Player.D)
			}
		}
		ist := fmt.Sprintf("%x", h.Sum(nil)[:6])
		if !ok || v != z || fmt.Sprintf("%.17g", v) != soll[c].zeit || n != soll[c].schritt || ist != soll[c].zustand {
			t.Errorf("Klasse %d: Zeit %.17g (%v), %d Schritte, Zustand %s – erwartet %s, %d, %s", c, v, ok, n, ist, soll[c].zeit, soll[c].schritt, soll[c].zustand)
		}
	}
}
