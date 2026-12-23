package api

// Meldungen fremder Nodes (R992).
//
// Jeder Node im Netz kann einen anderen bitten, einem hier angemeldeten Konto
// etwas auf den Sperrbildschirm zu schreiben. Bisher mit frei wählbarem Titel
// und Text – genug für „Dein Konto ist gesperrt, bitte …“ – und beliebig oft,
// weil nur gleiche Etiketten zusammengefasst wurden. Jetzt gilt der Wortlaut
// nur, wenn der Absender zu den Nodes des Empfängers gehört. Von allen anderen
// kommt höchstens ein fester Hinweis, und auch der nur selten.

import (
	"strings"
	"sync"
	"time"
	"unicode"
)

// meldeZaehler zählt Ereignisse je Schlüssel in einem gleitenden Zeitfenster.
type meldeZaehler struct {
	mu sync.Mutex
	m  map[string][]time.Time
}

// erlaubt vermerkt ein Ereignis, wenn im Fenster noch Platz ist.
func (z *meldeZaehler) erlaubt(schluessel string, hoechstens int, fenster time.Duration) bool {
	z.mu.Lock()
	defer z.mu.Unlock()
	jetzt := time.Now()
	if z.m == nil {
		z.m = map[string][]time.Time{}
	}
	if len(z.m) > 5000 { // gegen erfundene Kennungen
		for k, l := range z.m {
			if jetzt.Sub(l[len(l)-1]) > time.Hour {
				delete(z.m, k)
			}
		}
		if len(z.m) > 5000 {
			return false
		}
	}
	var rest []time.Time
	for _, t := range z.m[schluessel] {
		if jetzt.Sub(t) < fenster {
			rest = append(rest, t)
		}
	}
	if len(rest) >= hoechstens {
		z.m[schluessel] = rest
		return false
	}
	z.m[schluessel] = append(rest, jetzt)
	return true
}

var fremdeMeldungen, fremdeAnrufe meldeZaehler

// meldungVonFremdem entscheidet über eine Meldung, deren Absender nicht zu den
// Nodes des Empfängers gehört. Es bleiben nur Verkaufshinweise mit festem Text:
// Die Geräteliste kann veraltet sein, ein echter Verkauf soll nicht untergehen.
func meldungVonFremdem(peerID, fid string, m pushMeldungMsg) (pushMeldungMsg, bool) {
	link := ""
	switch {
	case strings.HasPrefix(m.Tag, "sale-"):
		link = "/listings/" + strings.TrimPrefix(m.Tag, "sale-")
	case strings.HasPrefix(m.Tag, "mp-pp-"):
		link = "/settings#paypal"
	case strings.HasPrefix(m.Tag, "hotspot-verkauf-"):
		link = "/settings#hotspot"
	default:
		return m, false
	}
	if strings.ContainsAny(link[1:], " \\?&%<>\"'") || strings.Contains(link, "//") || strings.Contains(link, "..") {
		return m, false
	}
	if !fremdeMeldungen.erlaubt("p|"+peerID, 6, time.Hour) || !fremdeMeldungen.erlaubt("f|"+fid, 6, time.Hour) {
		return m, false
	}
	m.Titel = "Möglicher Verkauf"
	m.Text = "Gemeldet von einem Node, der nicht zu deinen gehört. Bitte in Fundus prüfen."
	m.Link = link
	m.Tag = "fremd-" + m.Tag // verdrängt nie die echte Meldung
	return m, true
}

// anruferName kürzt den Namen aus einer fremden Anrufmeldung und nimmt
// Steuerzeichen und Zeilenumbrüche heraus.
func anruferName(roh string) string {
	var b strings.Builder
	n := 0
	for _, r := range roh {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		if n++; n > 40 {
			b.WriteRune('…')
			break
		}
		b.WriteRune(r)
	}
	name := strings.TrimSpace(b.String())
	if name == "" || strings.Contains(name, "://") {
		return "jemandem"
	}
	return name
}
