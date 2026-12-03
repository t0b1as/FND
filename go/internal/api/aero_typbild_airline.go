package api

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// R950: Fotos in den Farben der Airline. Ein Typfoto aus dem Wikipedia-Artikel
// zeigt irgendeine Airline (Karte 8D: Lufthansa-A321 mit American-Airlines-Foto).
// Bei Linienflugzeugen sucht der Node darum „Airline | Typ“ auf Commons und nimmt
// nur Dateien, deren Titel Airline UND Modell nennen. Findet er keins, malt die
// KI den Typ in den Farben der Airline.

const typAirlineTrenner = " | "

var (
	reAirlineRechtsform = regexp.MustCompile(`(?i)[,.]?\s+\b(AG|GmbH|SE|S\.?A\.?|S\.?p\.?A\.?|Ltd\.?|Limited|Inc\.?|PLC|LLC|Corp\.?|Co\.?|N\.?V\.?|B\.?V\.?|A/S|AB|ASA|KG)\s*$`)
	reAirlineFotoNein   = regexp.MustCompile(`(?i)\b(cockpit|cabin|interior|seat|seats|galley|lavatory|toilet|menu|engine|engines|wingtip|winglet|tail|model|diecast|scale|livery[- ]?drawing|ticket|crew|uniform)\b`)
)

// quartettAirline: bereinigter Name der Airline – leer bei Privat-, Militär-
// oder sonstigen Flugzeugen ohne bekannte Airline (dort zählt nur der Typ).
func quartettAirline(su *flugSumme) string {
	a := strings.TrimSpace(strings.NewReplacer(`"`, "", "|", " ").Replace(su.Airline)) // R955: nichts, was Suche oder Schlüssel stört
	for i := 0; i < 3; i++ {
		b := strings.TrimSpace(reAirlineRechtsform.ReplaceAllString(a, ""))
		if b == a {
			break
		}
		a = b
	}
	if len(a) < 3 {
		return ""
	}
	return a
}

// typAirlineSuche: Schlüssel für Zwischenspeicher und Suche, etwa
// „Lufthansa | Airbus A321“. Ohne Airline bleibt es beim Typ.
func typAirlineSuche(airline, q string) string {
	if airline == "" || q == "" {
		return q
	}
	return airline + typAirlineTrenner + q
}

func typAirlineTeilen(q string) (airline, typ string) {
	if i := strings.Index(q, typAirlineTrenner); i > 0 {
		return q[:i], q[i+len(typAirlineTrenner):]
	}
	return "", q
}

// airlineNamen: Schreibweisen, die im Dateititel stehen dürfen.
func airlineNamen(airline string) []string {
	n := []string{strings.ToLower(airline)}
	for _, v := range []string{"deutsche ", "the "} {
		if strings.HasPrefix(n[0], v) && len(n[0])-len(v) >= 4 {
			n = append(n, n[0][len(v):])
		}
	}
	return n
}

// airlineTitelPasst: Nennt der Dateititel Airline und Modell?
func airlineTitelPasst(airline, typ, titel string) bool {
	t := strings.ToLower(strings.NewReplacer("_", " ", "-", " ").Replace(strings.TrimPrefix(titel, "File:")))
	if reAirlineFotoNein.MatchString(t) {
		return false
	}
	treffer := false
	for _, n := range airlineNamen(airline) {
		if strings.Contains(t, strings.NewReplacer("-", " ").Replace(n)) {
			treffer = true
			break
		}
	}
	return treffer && typTitelPasst(typ, strings.TrimPrefix(titel, "File:"))
}

// typBildSuchenAirline: Commons-Dateisuche nach Airline und Typ.
func (s *Server) typBildSuchenAirline(q, airline, typ string) (*typBild, error) {
	_ = os.MkdirAll(s.typBildOrdner(), 0o755)
	schl := typBildSchluessel(q)
	ergebnis := &typBild{Stand: time.Now().Unix()}
	ablegen := func() (*typBild, error) {
		_ = jsonAtomar(filepath.Join(s.typBildOrdner(), schl+".json"), ergebnis, 0o644)
		return ergebnis, nil
	}
	var such struct {
		Query struct {
			Search []struct {
				Title string `json:"title"`
			} `json:"search"`
		} `json:"query"`
	}
	v := url.Values{"action": {"query"}, "format": {"json"}, "formatversion": {"2"}, "list": {"search"},
		"srnamespace": {"6"}, "srsearch": {`"` + airline + `" ` + typ + " filetype:bitmap"}, "srlimit": {"30"}}
	if err := typBildAbfrage("https://commons.wikimedia.org/w/api.php?"+v.Encode(), &such); err != nil {
		return nil, err
	}
	var dateien []string
	for _, t := range such.Query.Search {
		if airlineTitelPasst(airline, typ, t.Title) && len(dateien) < 12 {
			dateien = append(dateien, strings.TrimPrefix(t.Title, "File:"))
		}
	}
	if len(dateien) == 0 {
		return ablegen()
	}
	time.Sleep(time.Second)
	l, err := typBildInfos(dateien, typBildBreite)
	if err != nil {
		return nil, err
	}
	frei := map[string]map[string]any{}
	for _, k := range l {
		frei[k["datei"].(string)] = k
	}
	for _, d := range dateien { // Reihenfolge der Suche: bester Treffer zuerst
		k := frei[d]
		if k == nil {
			continue
		}
		time.Sleep(time.Second)
		daten, endung, err := typBildLaden(k["thumb"].(string))
		if err != nil {
			continue
		}
		if err := os.WriteFile(filepath.Join(s.typBildOrdner(), schl+"."+endung), daten, 0o644); err != nil {
			return nil, err
		}
		ergebnis.Original = true
		ergebnis.Datei = schl + "." + endung
		ergebnis.Lizenz, ergebnis.LizenzURL = k["lizenz"].(string), k["lizenz_url"].(string)
		ergebnis.Autor, ergebnis.Quelle = k["autor"].(string), k["quelle"].(string)
		ergebnis.Artikel = airline + " – " + typ
		return ablegen()
	}
	return ablegen()
}
