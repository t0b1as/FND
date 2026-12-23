package api

import (
	"strings"
	"testing"
	"time"

	"github.com/fundus/node/internal/chain"
)

func TestWacheR994(t *testing.T) {
	a, b, c := chain.Address{1}, chain.Address{2}, chain.Address{3}
	name := func(x chain.Address) string { return "pi" + string(rune('0'+x[0])) }
	bau := func(ich chain.Address, m map[chain.Address]int, alter int64) []wacheBefund {
		n := 0
		for _, x := range m {
			n += x
		}
		return wacheChain(chain.Beteiligung{Selbst: ich, Validatoren: []chain.Address{a, b, c}, Bloecke: m, Anzahl: n, SeitSek: 7200, KopfZeit: 1e6}, name, 1e6+alter)
	}
	if l := bau(a, map[chain.Address]int{a: 80, b: 80, c: 80}, 5); len(l) != 0 {
		t.Fatal("Fehlalarm", l)
	}
	if l := bau(a, map[chain.Address]int{a: 240}, 5); len(l) != 1 || l[0].Art != "allein" {
		t.Fatal(l)
	}
	l := bau(a, map[chain.Address]int{a: 120, b: 120}, 5)
	if len(l) != 1 || !l[0].Melden || !strings.Contains(l[0].Titel, "pi3") {
		t.Fatal(l)
	}
	if l := bau(b, map[chain.Address]int{a: 120, b: 120}, 5); len(l) != 1 || l[0].Melden {
		t.Fatal("doppelte Meldung", l)
	}
	if l := bau(chain.Address{9}, map[chain.Address]int{a: 120, b: 60, c: 60}, 3600); len(l) != 1 || l[0].Art != "stillstand" {
		t.Fatal(l)
	}
	if l := bau(a, map[chain.Address]int{a: 50}, 5); l != nil {
		t.Fatal("zu wenig Blöcke gewertet")
	}

	wacheDaten = wacheStand{Namen: map[string]string{}, Offen: map[string]wacheOffen{}}
	t0 := time.Unix(2e9, 0)
	ja := func(string) (bool, bool) { return true, true }
	unklar := func(string) (bool, bool) { return false, false }
	still := func(string) (bool, bool) { return true, false }
	runde := func(l []wacheBefund, min int, f func(string) (bool, bool)) int {
		return len(wacheAbgleichen(l, t0.Add(time.Duration(min)*time.Minute), f))
	}
	for i, x := range []struct {
		l    []wacheBefund
		min  int
		f    func(string) (bool, bool)
		soll int
	}{{l, 0, ja, 0}, {l, 5, ja, 1}, {l, 10, ja, 0}, {l, 5 + 24*60, ja, 1}, {nil, 1500, unklar, 0}, {nil, 1505, ja, 1}, {nil, 1510, ja, 0},
		{l, 3000, ja, 0}, {l, 3005, ja, 1}, {nil, 3010, still, 0}, {nil, 3015, ja, 0}} {
		if n := runde(x.l, x.min, x.f); n != x.soll {
			t.Fatalf("Schritt %d: %d Meldungen, erwartet %d", i, n, x.soll)
		}
	}
	if h := wacheHinweise([]diagHinweis{{"gruen", "ok"}}); len(h) != 1 || h[0].Stufe != "gruen" {
		t.Fatal(h)
	}
}
