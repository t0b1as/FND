package api

// Flugnummern (R975): alle aufgezeichneten Flüge einer Flugnummer übereinander.
//
// Die Spuren liegen tageweise vor (flugdaten/spuren/JJJJMMTT.jsonl.gz), die
// Tagestabellen wissen, welches Flugzeug an welchem Tag unter welcher
// Flugnummer unterwegs war. Daraus:
//
//   GET /api/v1/aeronautik/aufzeichnung/flug            → Liste der Flugnummern
//   GET /api/v1/aeronautik/aufzeichnung/flug?nr=DLH400  → alle Spuren dieser Nummer
//
// Gelesen werden nur die Tage, an denen die Nummer vorkam, und darin nur die
// Zeilen der betreffenden Flugzeuge. Lange Spuren werden ausgedünnt.

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

var (
	reFlugNr = regexp.MustCompile(`^[A-Z0-9]{2,8}$`)
	// IATA-Flugnummer: zwei Zeichen Airline (mindestens ein Buchstabe), dann die Zahl
	reFlugNrIATA = regexp.MustCompile(`^([A-Z][A-Z0-9]|[0-9][A-Z])0*([1-9][0-9]{0,3}[A-Z]?)$`)
	// Strecke: zwei Flughafen-Kürzel (IATA 3, ICAO 4 Zeichen), getrennt durch Strich, Pfeil, Schrägstrich oder Leerzeichen
	reFlugRoute  = regexp.MustCompile(`^([A-Z]{3,4})\s*(?:-|–|—|>|/|\s)\s*>?\s*([A-Z]{3,4})$`)
	reFlugNrZahl = regexp.MustCompile(`^[A-Z0-9]{2,3}?0*([1-9][0-9]{0,3}[A-Z]?)$`)

	flugNrMu     sync.Mutex
	flugNrListe  []flugNrEintrag
	flugNrIndex  map[string][]flugNrTag // Flugnummer → Tage mit Flugzeugen
	flugNrZeit   time.Time
	flugNrLaeuft bool
	flugNrBauMu  sync.Mutex
)

const (
	flugNrLuecke    = 20 * 60.0 // s ohne Meldung: neuer Flug
	flugNrPunkteMax = 300       // je Flug, nach dem Ausdünnen
	flugNrFluegeMax = 250
	flugNrFrist     = 25 * time.Second
)

type flugNrEintrag struct {
	Nr    string `json:"nr"`
	Tage  int    `json:"tage"`
	Route string `json:"route,omitempty"`
}

type flugNrTag struct {
	Tag  string
	Hexe []string
}

type flugNrFlug struct {
	Tag         string       `json:"tag"`
	Hex         string       `json:"hex"`
	Nr          string       `json:"nr,omitempty"` // Rufzeichen (bei der Suche nach Strecke verschieden)
	Start       float64      `json:"start"`
	Ende        float64      `json:"ende"`
	Typ         string       `json:"typ,omitempty"`
	Kennzeichen string       `json:"kennzeichen,omitempty"`
	Route       string       `json:"route,omitempty"`
	Punkte      [][4]float64 `json:"punkte"` // t, lat, lon, höhe_m (-1 Boden)
}

func flugNrNorm(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(s), ""))
}

// flugNrVerzeichnis: Flugnummern aller Tage, für die es Spuren gibt (10 min
// zwischengespeichert; der laufende Tag kommt aus dem Speicher).
func (s *Server) flugNrVerzeichnis() ([]flugNrEintrag, map[string][]flugNrTag) {
	flugNrMu.Lock()
	if flugNrIndex != nil {
		// R977: Ein vorhandenes Verzeichnis sofort liefern. Ist es älter als
		// 10 Minuten, wird es im Hintergrund erneuert – das Lesen aller
		// Tagestabellen dauert auf einem Pi mit vielen Tagen spürbar, und
		// darauf soll die Vorschlagsliste nicht warten.
		liste, index := flugNrListe, flugNrIndex
		if time.Since(flugNrZeit) > 10*time.Minute && !flugNrLaeuft {
			flugNrLaeuft = true
			go func() {
				defer func() { _ = recover(); flugNrMu.Lock(); flugNrLaeuft = false; flugNrMu.Unlock() }()
				l, i := s.flugNrBauen()
				flugNrMu.Lock()
				flugNrListe, flugNrIndex, flugNrZeit = l, i, time.Now()
				flugNrMu.Unlock()
			}()
		}
		flugNrMu.Unlock()
		return liste, index
	}
	flugNrMu.Unlock()
	flugNrBauMu.Lock() // erster Aufruf: nur einer baut, die anderen warten darauf
	defer flugNrBauMu.Unlock()
	flugNrMu.Lock()
	if flugNrIndex != nil {
		liste, index := flugNrListe, flugNrIndex
		flugNrMu.Unlock()
		return liste, index
	}
	flugNrMu.Unlock()
	liste, index := s.flugNrBauen()
	flugNrMu.Lock()
	flugNrListe, flugNrIndex, flugNrZeit = liste, index, time.Now()
	flugNrMu.Unlock()
	return liste, index
}

func (s *Server) flugNrBauen() ([]flugNrEintrag, map[string][]flugNrTag) {
	index := map[string][]flugNrTag{}
	routen := map[string]string{}
	dateien, _ := filepath.Glob(filepath.Join(s.flugOrdner("spuren"), "*.jsonl.gz"))
	sort.Strings(dateien)
	for _, d := range dateien {
		tag := strings.TrimSuffix(filepath.Base(d), ".jsonl.gz")
		if !reFlugTag.MatchString(tag) {
			continue
		}
		jeNr := map[string][]string{}
		for hex, su := range s.flugTabelle("tag-" + tag) {
			if su == nil {
				continue
			}
			for _, f := range su.Flug {
				nr := flugNrNorm(f)
				if !reFlugNr.MatchString(nr) {
					continue
				}
				jeNr[nr] = append(jeNr[nr], hex)
				if su.Route != "" && len(su.Flug) == 1 {
					routen[nr] = su.Route
				}
			}
		}
		for nr, hexe := range jeNr {
			sort.Strings(hexe)
			index[nr] = append(index[nr], flugNrTag{Tag: tag, Hexe: hexe})
		}
	}
	liste := make([]flugNrEintrag, 0, len(index))
	for nr, tage := range index {
		liste = append(liste, flugNrEintrag{Nr: nr, Tage: len(tage), Route: routen[nr]})
	}
	sort.Slice(liste, func(i, j int) bool {
		if liste[i].Tage != liste[j].Tage {
			return liste[i].Tage > liste[j].Tage
		}
		return liste[i].Nr < liste[j].Nr
	})
	return liste, index
}

// flugNrTagLesen: die Flüge der gesuchten Nummern aus der Spurdatei eines
// Tages. eindeutig: Flugzeug → seine einzige Flugnummer an dem Tag.
func flugNrTagLesen(pfad, tag string, nrs map[string]bool, hexe []string, eindeutig map[string]string) []flugNrFlug {
	f, err := os.Open(pfad)
	if err != nil {
		return nil
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil
	}
	defer gz.Close()
	gz.Multistream(true)
	muster := make([][]byte, len(hexe))
	for i, h := range hexe {
		muster[i] = []byte(`"` + h + `"`)
	}
	offen := map[string]*flugNrFlug{}
	var fertig []flugNrFlug
	sc := bufio.NewScanner(gz)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		zeile := sc.Bytes()
		treffer := false
		for _, m := range muster {
			if bytes.Contains(zeile, m) {
				treffer = true
				break
			}
		}
		if !treffer {
			continue
		}
		var z []any
		if json.Unmarshal(zeile, &z) != nil || len(z) < 5 {
			continue
		}
		t, _ := z[0].(float64)
		hex, _ := z[1].(string)
		lat, ok1 := z[2].(float64)
		lon, ok2 := z[3].(float64)
		hoehe, _ := z[4].(float64)
		ruf := ""
		if len(z) > 9 {
			ruf, _ = z[9].(string)
		}
		ruf = flugNrNorm(ruf)
		// Zeilen ohne Rufzeichen zählen nur, wenn das Flugzeug an dem Tag
		// ausschließlich unter einer der gesuchten Nummern flog.
		if ruf == "" {
			ruf = eindeutig[hex]
		}
		if !ok1 || !ok2 || (lat == 0 && lon == 0) || !nrs[ruf] {
			continue
		}
		schl := hex + "|" + ruf
		fl := offen[schl]
		if fl != nil && t-fl.Ende > flugNrLuecke {
			fertig = append(fertig, *fl)
			fl = nil
		}
		if fl == nil {
			fl = &flugNrFlug{Tag: tag, Hex: hex, Nr: ruf, Start: t}
			offen[schl] = fl
		}
		fl.Ende = t
		fl.Punkte = append(fl.Punkte, [4]float64{t, lat, lon, hoehe})
	}
	for _, fl := range offen {
		fertig = append(fertig, *fl)
	}
	out := fertig[:0]
	for _, fl := range fertig {
		if len(fl.Punkte) < 2 {
			continue
		}
		if n := len(fl.Punkte); n > flugNrPunkteMax { // ausdünnen, Anfang und Ende bleiben
			schritt := float64(n-1) / float64(flugNrPunkteMax-1)
			duenn := make([][4]float64, 0, flugNrPunkteMax)
			for i := 0; i < flugNrPunkteMax; i++ {
				duenn = append(duenn, fl.Punkte[int(float64(i)*schritt+0.5)])
			}
			fl.Punkte = duenn
		}
		out = append(out, fl)
	}
	return out
}

// flugRouteNorm: "fra – beg", "FRA>BEG", "FRA BEG" → "FRA-BEG" ("" = keine Strecke).
func flugRouteNorm(t string) string {
	m := reFlugRoute.FindStringSubmatch(strings.ToUpper(strings.TrimSpace(t)))
	if m == nil {
		return ""
	}
	return m[1] + "-" + m[2]
}

type flugRouteEintrag struct {
	Route   string `json:"route"`
	Nummern int    `json:"nummern"`
	Tage    int    `json:"tage"`
}

// flugRouten: Strecken aus dem Verzeichnis – Strecke → Flugnummern.
func flugRouten(liste []flugNrEintrag) (map[string][]string, []flugRouteEintrag) {
	nrs := map[string][]string{}
	tage := map[string]int{}
	for _, e := range liste {
		if r := flugRouteNorm(e.Route); r != "" {
			nrs[r] = append(nrs[r], e.Nr)
			tage[r] += e.Tage
		}
	}
	out := make([]flugRouteEintrag, 0, len(nrs))
	for r, l := range nrs {
		out = append(out, flugRouteEintrag{Route: r, Nummern: len(l), Tage: tage[r]})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Tage != out[j].Tage {
			return out[i].Tage > out[j].Tage
		}
		return out[i].Route < out[j].Route
	})
	return nrs, out
}

// GET /api/v1/aeronautik/aufzeichnung/flug[?nr=…|?route=VON-NACH]
func (s *Server) flugNachNummer(c *gin.Context) {
	if !isLANRequest(c) && !extRateAllow("flugnr:"+clientIP(c), 20) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Zu viele Anfragen."})
		return
	}
	nr := flugNrNorm(c.Query("nr"))
	route := ""
	if q := strings.TrimSpace(c.Query("route")); q != "" {
		if route = flugRouteNorm(q); route == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Strecke: zwei Flughafen-Kürzel, z. B. FRA-BEG"})
			return
		}
		nr = ""
	}
	if nr != "" && !reFlugNr.MatchString(nr) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Flugnummer: 2 bis 8 Buchstaben und Ziffern, z. B. DLH400"})
		return
	}
	if !s.flugLokal() && s.flugWeiterleiten(c, flugFernAnfrage{Art: "flug", Nr: nr, Route: route}, 40*time.Second) {
		return // vom Pi mit Empfänger
	}
	liste, index := s.flugNrVerzeichnis()
	routenNrs, routen := flugRouten(liste)
	if nr == "" && route == "" {
		if len(liste) > 4000 {
			liste = liste[:4000]
		}
		if len(routen) > 2000 {
			routen = routen[:2000]
		}
		c.JSON(http.StatusOK, gin.H{"nummern": liste, "routen": routen, "airlines": flugAirlineICAO})
		return
	}
	gesucht, vorschlaege := "", []flugNrEintrag{}
	routenVorschlaege := []flugRouteEintrag{}
	var nrs []string
	if route != "" {
		// R978: Strecke → alle Flugnummern, die sie bedienen
		nrs = routenNrs[route]
		if len(nrs) == 0 { // Gegenrichtung und Strecken mit einem der beiden Flughäfen anbieten
			teile := strings.SplitN(route, "-", 2)
			gegen := teile[1] + "-" + teile[0]
			for _, e := range routen {
				if e.Route == gegen {
					routenVorschlaege = append(routenVorschlaege, e)
				}
			}
			for _, e := range routen {
				t := strings.SplitN(e.Route, "-", 2)
				if e.Route != gegen && len(routenVorschlaege) < 10 && (t[0] == teile[0] || t[1] == teile[1]) {
					routenVorschlaege = append(routenVorschlaege, e)
				}
			}
		}
	} else {
		// R976: Auf dem Ticket steht die IATA-Nummer (JU350), gefunkt wird das
		// ICAO-Rufzeichen (ASL350). Nichts gefunden → übersetzen bzw. Nummern mit
		// derselben Zahl vorschlagen.
		if len(index[nr]) == 0 {
			if m := reFlugNrIATA.FindStringSubmatch(nr); m != nil {
				if icao := flugAirlineICAO[m[1]]; icao != "" && len(index[icao+m[2]]) > 0 {
					gesucht, nr = nr, icao+m[2]
				}
			}
			if m := reFlugNrZahl.FindStringSubmatch(nr); len(index[nr]) == 0 && m != nil {
				gleich := regexp.MustCompile(`^[A-Z]{3}0*` + m[1] + `$`)
				for _, e := range liste {
					if gleich.MatchString(e.Nr) && len(vorschlaege) < 8 {
						vorschlaege = append(vorschlaege, e)
					}
				}
			}
		}
		nrs = []string{nr}
	}
	// je Tag: welche Flugzeuge unter welchen der gesuchten Nummern
	gesuchtNr := map[string]bool{}
	jeTag := map[string]map[string]bool{} // Tag → Flugzeuge
	for _, n := range nrs {
		gesuchtNr[n] = true
		for _, t := range index[n] {
			if jeTag[t.Tag] == nil {
				jeTag[t.Tag] = map[string]bool{}
			}
			for _, h := range t.Hexe {
				jeTag[t.Tag][h] = true
			}
		}
	}
	tage := make([]string, 0, len(jeTag))
	for t := range jeTag {
		tage = append(tage, t)
	}
	sort.Strings(tage)
	flugMu.Lock()
	s.flugSpurenSchreiben() // laufende Minute mitnehmen
	flugMu.Unlock()
	ende := time.Now().Add(flugNrFrist)
	fluege := []flugNrFlug{}
	unvollstaendig := false
	for i := len(tage) - 1; i >= 0; i-- { // neueste zuerst
		if time.Now().After(ende) || len(fluege) >= flugNrFluegeMax {
			unvollstaendig = true
			break
		}
		tag := tage[i]
		tab := s.flugTabelle("tag-" + tag)
		eindeutig := map[string]string{}
		hexe := make([]string, 0, len(jeTag[tag]))
		for h := range jeTag[tag] {
			hexe = append(hexe, h)
			if su := tab[h]; su != nil && len(su.Flug) == 1 {
				eindeutig[h] = flugNrNorm(su.Flug[0])
			}
		}
		for _, fl := range flugNrTagLesen(filepath.Join(s.flugOrdner("spuren"), tag+".jsonl.gz"), tag, gesuchtNr, hexe, eindeutig) {
			if su := tab[fl.Hex]; su != nil {
				fl.Typ, fl.Kennzeichen = su.Typ, su.Kennzeichen
				if len(su.Flug) == 1 {
					fl.Route = su.Route
				}
			}
			fluege = append(fluege, fl)
		}
	}
	sort.Slice(fluege, func(i, j int) bool { return fluege[i].Start > fluege[j].Start })
	sort.Strings(nrs)
	lat, lon := s.marktPosition()
	c.JSON(http.StatusOK, gin.H{"nr": nr, "route": route, "nummern": nrs, "gesucht": gesucht, "vorschlaege": vorschlaege,
		"routen_vorschlaege": routenVorschlaege, "fluege": fluege, "tage": len(tage), "unvollstaendig": unvollstaendig,
		"standort": gin.H{"lat": lat, "lon": lon}, "node": aeroNodeName()})
}

// flugAirlineICAO: IATA-Kürzel (Ticket) → ICAO-Kürzel (Rufzeichen im Funk).
// Nur gängige Gesellschaften; was fehlt, fängt der Vorschlag über die Zahl ab.
var flugAirlineICAO = map[string]string{
	"LH": "DLH", "EW": "EWG", "4Y": "OCN", "EN": "DLA", "DE": "CFG", "X3": "TUI", "LX": "SWR", "WK": "EDW", "OS": "AUA", "SN": "BEL",
	"FR": "RYR", "RK": "RUK", "U2": "EZY", "EC": "EJU", "DS": "EZS", "W6": "WZZ", "W4": "WMT", "W9": "WUK", "VY": "VLG", "HV": "TRA", "TO": "TVF",
	"BA": "BAW", "VS": "VIR", "LS": "EXS", "BY": "TOM", "EI": "EIN", "AF": "AFR", "KL": "KLM", "LG": "LGL", "IB": "IBE", "I2": "IBS", "UX": "AEA",
	"TP": "TAP", "AZ": "ITY", "SK": "SAS", "AY": "FIN", "FI": "ICE", "BT": "BTI", "LO": "LOT", "OK": "CSA", "QS": "TVS", "RO": "ROT", "FB": "LZB",
	"JU": "ASL", "OU": "CTN", "A3": "AEE", "TK": "THY", "PC": "PGT", "XQ": "SXS", "VF": "TKJ", "XC": "CAI", "LY": "ELY", "ME": "MEA", "RJ": "RJA",
	"EK": "UAE", "FZ": "FDB", "QR": "QTR", "EY": "ETD", "G9": "ABY", "SV": "SVA", "XY": "KNE", "GF": "GFA", "WY": "OMA", "KU": "KAC", "J9": "JZR",
	"MS": "MSR", "SM": "MSC", "AT": "RAM", "TU": "TAR", "ET": "ETH", "SA": "SAA", "HY": "UZB", "KC": "KZR", "J2": "AHY",
	"AA": "AAL", "UA": "UAL", "DL": "DAL", "AC": "ACA", "WS": "WJA", "B6": "JBU", "AM": "AMX", "LA": "LAN", "AV": "AVA", "CM": "CMP",
	"SQ": "SIA", "CX": "CPA", "NH": "ANA", "JL": "JAL", "KE": "KAL", "OZ": "AAR", "CA": "CCA", "MU": "CES", "CZ": "CSN", "HU": "CHH",
	"TG": "THA", "MH": "MAS", "VN": "HVN", "BR": "EVA", "CI": "CAL", "AI": "AIC", "6E": "IGO", "PK": "PIA", "UL": "ALK", "QF": "QFA", "NZ": "ANZ",
	"5X": "UPS", "FX": "FDX", "CV": "CLX", "QY": "BCS", "3V": "TAY", "TB": "JAF", "OR": "TFL", "6B": "BLX", "D8": "NSZ",
}
