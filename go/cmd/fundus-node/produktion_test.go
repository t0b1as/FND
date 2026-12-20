package main

import (
	"testing"
	"time"
)

// R983: Wann ein Validator mit dem Bauen wartet. Befund vom 71er: Nach einem
// Astwechsel startete er neu, bekam von den selbst gerade startenden Peers
// keine Auskunft, baute nach 30 s allein weiter und verlor wieder.
func TestProduktionWartenR983(t *testing.T) {
	s, m := time.Second, time.Minute
	faelle := []struct {
		name                     string
		auskunft                 bool
		peer, eigen              uint64
		seit                     time.Duration
		hatPeers, nachAstwechsel bool
		warten                   bool
	}{
		{"Peer weiter", true, 1000, 900, 2 * m, true, false, true},
		{"Peer weiter, auch nach langer Zeit", true, 1000, 900, 5 * time.Hour, true, false, true},
		{"gleichauf", true, 1000, 1000, 2 * s, true, false, false},
		{"Peer einen Block voraus", true, 1001, 1000, 2 * s, true, false, false},
		{"gleichauf nach Astwechsel", true, 1000, 1000, 2 * s, true, true, false},
		{"allein, frisch gestartet", false, 0, 900, 10 * s, false, false, true},
		{"allein, nach 30 s", false, 0, 900, 31 * s, false, false, false},
		{"Peers ohne Auskunft, 2 min", false, 0, 900, 2 * m, true, false, true},
		{"Peers ohne Auskunft, 6 min", false, 0, 900, 6 * m, true, false, false},
		{"nach Astwechsel ohne Auskunft, 10 min", false, 0, 900, 10 * m, false, true, true},
		{"nach Astwechsel ohne Auskunft, 31 min", false, 0, 900, 31 * m, true, true, false},
	}
	for _, f := range faelle {
		if w, _ := produktionWarten(f.auskunft, f.peer, f.eigen, f.seit, f.hatPeers, f.nachAstwechsel); w != f.warten {
			t.Errorf("%s: warten=%v, erwartet %v", f.name, w, f.warten)
		}
	}
}
