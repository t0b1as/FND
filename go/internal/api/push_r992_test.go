package api

import (
	"strings"
	"testing"
	"time"
)

func TestFremdeMeldungR992(t *testing.T) {
	fremdeMeldungen = meldeZaehler{}
	falle := pushMeldungMsg{Titel: "Konto gesperrt", Text: "Hier anmelden", Link: "/x", Tag: "hinweis"}
	if _, ok := meldungVonFremdem("p", "f", falle); ok {
		t.Fatal("freie Meldung angenommen")
	}
	falle.Tag = "sale-l1"
	m, ok := meldungVonFremdem("p", "f", falle)
	if !ok || strings.Contains(m.Titel+m.Text, "Konto") || m.Link != "/listings/l1" || m.Tag != "fremd-sale-l1" {
		t.Fatal(m, ok)
	}
	for _, tag := range []string{"sale-/boese.de", "sale-../admin", "sale-a?b=c"} {
		falle.Tag = tag
		if _, ok := meldungVonFremdem("p", "f", falle); ok {
			t.Fatal("angenommen: ", tag)
		}
	}
	falle.Tag = "sale-l1"
	n := 0
	for i := 0; i < 20; i++ {
		if _, ok := meldungVonFremdem("p", "f", falle); ok {
			n++
		}
	}
	if n != 5 {
		t.Fatal("Grenze: ", n)
	}
}

func TestAnrufSperreR992(t *testing.T) {
	var z meldeZaehler
	if !z.erlaubt("f|stoerer", 1, 50*time.Millisecond) || z.erlaubt("f|stoerer", 1, 50*time.Millisecond) {
		t.Fatal("Wiederholung")
	}
	if !z.erlaubt("f|freund", 1, 50*time.Millisecond) {
		t.Fatal("Störer schaltet echten Anruf stumm")
	}
	time.Sleep(60 * time.Millisecond)
	if !z.erlaubt("f|stoerer", 1, 50*time.Millisecond) {
		t.Fatal("Fenster läuft nicht ab")
	}
	for roh, soll := range map[string]string{"": "jemandem", " Sofia ": "Sofia", "A\nB\u202e": "AB", "https://x.y": "jemandem", strings.Repeat("ä", 60): strings.Repeat("ä", 40) + "…"} {
		if n := anruferName(roh); n != soll {
			t.Errorf("%q → %q", roh, n)
		}
	}
}
