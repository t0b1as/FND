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

	flugNrMu    sync.Mutex
	flugNrListe []flugNrEintrag
	flugNrIndex map[string][]flugNrTag // Flugnummer → Tage mit Flugzeugen
	flugNrZeit  time.Time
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
	defer flugNrMu.Unlock()
	if flugNrIndex != nil && time.Since(flugNrZeit) < 10*time.Minute {
		return flugNrListe, flugNrIndex
	}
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
	flugNrListe, flugNrIndex, flugNrZeit = liste, index, time.Now()
	return liste, index
}

// flugNrTagLesen: die Flüge einer Nummer aus der Spurdatei eines Tages.
func flugNrTagLesen(pfad, tag, nr string, hexe []string, eindeutig map[string]bool) []flugNrFlug {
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
		// ausschließlich unter dieser Nummer flog.
		if !ok1 || !ok2 || (lat == 0 && lon == 0) || (ruf != nr && !(ruf == "" && eindeutig[hex])) {
			continue
		}
		fl := offen[hex]
		if fl != nil && t-fl.Ende > flugNrLuecke {
			fertig = append(fertig, *fl)
			fl = nil
		}
		if fl == nil {
			fl = &flugNrFlug{Tag: tag, Hex: hex, Start: t}
			offen[hex] = fl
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

// GET /api/v1/aeronautik/aufzeichnung/flug[?nr=…]
func (s *Server) flugNachNummer(c *gin.Context) {
	if !isLANRequest(c) && !extRateAllow("flugnr:"+clientIP(c), 20) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Zu viele Anfragen."})
		return
	}
	nr := flugNrNorm(c.Query("nr"))
	if nr != "" && !reFlugNr.MatchString(nr) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Flugnummer: 2 bis 8 Buchstaben und Ziffern, z. B. DLH400"})
		return
	}
	if !s.flugLokal() && s.flugWeiterleiten(c, flugFernAnfrage{Art: "flug", Nr: nr}, 40*time.Second) {
		return // vom Pi mit Empfänger
	}
	liste, index := s.flugNrVerzeichnis()
	if nr == "" {
		if len(liste) > 4000 {
			liste = liste[:4000]
		}
		c.JSON(http.StatusOK, gin.H{"nummern": liste})
		return
	}
	tage := index[nr]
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
		t := tage[i]
		tab := s.flugTabelle("tag-" + t.Tag)
		eindeutig := map[string]bool{}
		for _, h := range t.Hexe {
			if su := tab[h]; su != nil && len(su.Flug) == 1 {
				eindeutig[h] = true
			}
		}
		for _, fl := range flugNrTagLesen(filepath.Join(s.flugOrdner("spuren"), t.Tag+".jsonl.gz"), t.Tag, nr, t.Hexe, eindeutig) {
			if su := tab[fl.Hex]; su != nil {
				fl.Typ, fl.Kennzeichen, fl.Route = su.Typ, su.Kennzeichen, su.Route
			}
			fluege = append(fluege, fl)
		}
	}
	sort.Slice(fluege, func(i, j int) bool { return fluege[i].Start > fluege[j].Start })
	lat, lon := s.marktPosition()
	c.JSON(http.StatusOK, gin.H{"nr": nr, "fluege": fluege, "tage": len(tage), "unvollstaendig": unvollstaendig,
		"standort": gin.H{"lat": lat, "lon": lon}, "node": aeroNodeName()})
}
