package api

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fundus/node/internal/config"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func TestFlugNachNummerR975(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	s := &Server{cfg: &config.Config{DataDir: dir}, log: zap.NewNop()}
	_ = os.MkdirAll(s.flugOrdner("spuren"), 0o755)
	_ = os.MkdirAll(s.flugOrdner("tabellen"), 0o755)
	flugNrMu.Lock()
	flugNrIndex = nil
	flugNrMu.Unlock()

	tag := func(tag string, tab map[string]*flugSumme, zeilen [][]any) {
		b, _ := json.Marshal(tab)
		_ = os.WriteFile(filepath.Join(s.flugOrdner("tabellen"), "tag-"+tag+".json"), b, 0o644)
		f, _ := os.Create(filepath.Join(s.flugOrdner("spuren"), tag+".jsonl.gz"))
		// wie die Aufzeichnung: mehrere angehängte gzip-Abschnitte
		for i := 0; i < len(zeilen); i += 500 {
			gz := gzip.NewWriter(f)
			for _, z := range zeilen[i:min(i+500, len(zeilen))] {
				j, _ := json.Marshal(z)
				_, _ = gz.Write(append(j, '\n'))
			}
			_ = gz.Close()
		}
		_ = f.Close()
	}
	t1 := float64(time.Date(2026, 12, 10, 8, 0, 0, 0, time.Local).Unix())
	var z1 [][]any
	for i := 0; i < 900; i++ { // DLH400 mit aaa111: 900 Punkte → ausgedünnt
		ruf := "DLH400"
		if i%7 == 0 {
			ruf = "" // Meldung ohne Rufzeichen – zählt, weil aaa111 nur DLH400 flog
		}
		z1 = append(z1, []any{t1 + float64(i), "aaa111", 50 + float64(i)*0.001, 8.5, 10000, 800, 90, 0, 12, ruf})
		z1 = append(z1, []any{t1 + float64(i), "bbb222", 49.0, 9.0, 9000, 700, 10, 0, 40, "EWG12"}) // fremd
	}
	for i := 0; i < 50; i++ { // zweiter Flug derselben Nummer am selben Tag, 3 h später, anderes Flugzeug
		z1 = append(z1, []any{t1 + 10800 + float64(i), "ccc333", 51.0, 8.0 + float64(i)*0.01, -1, 30, 0, 0, 5, "DLH400 "})
	}
	// ccc333 flog an dem Tag auch DLH401 – dessen Zeilen und die ohne Rufzeichen zählen nicht
	z1 = append(z1, []any{t1 + 20000, "ccc333", 52.0, 8.0, 500, 300, 0, 0, 5, "DLH401"}, []any{t1 + 20001, "ccc333", 52.0, 8.0, 500, 300, 0, 0, 5, ""})
	for i := 0; i < 30; i++ { // zweite Gesellschaft auf derselben Strecke
		z1 = append(z1, []any{t1 + 5000 + float64(i*5), "ddd444", 50.2, 8.4 + float64(i)*0.01, 3000 + float64(i*100), 500, 270, 300, 20, "UAL961"})
	}
	tag("20261210", map[string]*flugSumme{
		"aaa111": {Hex: "aaa111", Flug: []string{"DLH400"}, Typ: "Boeing 747-8", Kennzeichen: "D-ABYA", Route: "FRA–JFK"},
		"ddd444": {Hex: "ddd444", Flug: []string{"UAL961"}, Typ: "Boeing 777", Route: "FRA–JFK"},
		"bbb222": {Hex: "bbb222", Flug: []string{"EWG12"}},
		"ccc333": {Hex: "ccc333", Flug: []string{"DLH400", "DLH401"}},
	}, z1)
	t2 := float64(time.Date(2026, 12, 11, 8, 5, 0, 0, time.Local).Unix())
	var z2 [][]any
	for i := 0; i < 20; i++ {
		z2 = append(z2, []any{t2 + float64(i*10), "aaa111", 50.1, 8.5 + float64(i)*0.01, 9500, 790, 92, 0, 14, "DLH400"})
	}
	tag("20261211", map[string]*flugSumme{"aaa111": {Hex: "aaa111", Flug: []string{"DLH400"}, Typ: "Boeing 747-8"}}, z2)

	hole := func(q string) (int, map[string]json.RawMessage) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/api/v1/aeronautik/aufzeichnung/flug"+q, nil)
		c.Request.RemoteAddr = "127.0.0.1:1"
		s.flugNachNummer(c)
		var m map[string]json.RawMessage
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m
	}
	// Liste: häufigste zuerst
	code, m := hole("")
	var liste []flugNrEintrag
	_ = json.Unmarshal(m["nummern"], &liste)
	if code != 200 || len(liste) != 4 || liste[0].Nr != "DLH400" || liste[0].Tage != 2 || liste[0].Route != "FRA–JFK" {
		t.Fatalf("Liste %d %+v", code, liste)
	}
	if c, _ := hole("?nr=DL%3CH"); c != 400 {
		t.Fatal("ungültige Nummer angenommen", c)
	}
	// Flüge von DLH400: drei, neueste zuerst
	code, m = hole("?nr=dlh%20400")
	var fl []flugNrFlug
	_ = json.Unmarshal(m["fluege"], &fl)
	if code != 200 || len(fl) != 3 {
		t.Fatalf("Flüge %d: %d %s", code, len(fl), fmt.Sprint(string(m["fluege"]))[:200])
	}
	if fl[0].Tag != "20261211" || len(fl[0].Punkte) != 20 || fl[0].Typ != "Boeing 747-8" {
		t.Fatalf("neuester %+v", fl[0].Tag)
	}
	if fl[1].Hex != "ccc333" || len(fl[1].Punkte) != 50 || fl[1].Punkte[0][3] != -1 {
		t.Fatalf("zweiter %s %d", fl[1].Hex, len(fl[1].Punkte))
	}
	a := fl[2]
	if a.Hex != "aaa111" || len(a.Punkte) != flugNrPunkteMax || a.Punkte[0][0] != t1 || a.Punkte[len(a.Punkte)-1][0] != t1+899 ||
		a.Kennzeichen != "D-ABYA" || a.Route != "FRA–JFK" || a.Nr != "DLH400" {
		t.Fatalf("erster %s %d %v", a.Hex, len(a.Punkte), a.Punkte[len(a.Punkte)-1])
	}
	if _, m := hole("?nr=XXX1"); string(m["fluege"]) != "[]" {
		t.Fatal("unbekannte Nummer", string(m["fluege"]))
	}
	// R976: IATA-Nummer vom Ticket → ICAO-Rufzeichen; sonst Vorschläge über die Zahl
	code, m = hole("?nr=LH400")
	_ = json.Unmarshal(m["fluege"], &fl)
	if code != 200 || len(fl) != 3 || string(m["nr"]) != `"DLH400"` || string(m["gesucht"]) != `"LH400"` {
		t.Fatalf("IATA: %d %d %s %s", code, len(fl), m["nr"], m["gesucht"])
	}
	_, m = hole("?nr=ZZ0012")
	var vor []flugNrEintrag
	_ = json.Unmarshal(m["vorschlaege"], &vor)
	if len(vor) != 1 || vor[0].Nr != "EWG12" || string(m["fluege"]) != "[]" {
		t.Fatalf("Vorschläge %+v", vor)
	}
	// R978: Suche nach Strecke – alle Gesellschaften, die sie bedienen
	_, m = hole("")
	var rl []flugRouteEintrag
	_ = json.Unmarshal(m["routen"], &rl)
	if len(rl) != 1 || rl[0].Route != "FRA-JFK" || rl[0].Nummern != 2 || rl[0].Tage != 3 {
		t.Fatalf("Strecken %+v", rl)
	}
	for _, q := range []string{"FRA-JFK", "fra%20%E2%80%93%20jfk", "FRA%3EJFK", "FRA%20JFK"} {
		code, m = hole("?route=" + q)
		_ = json.Unmarshal(m["fluege"], &fl)
		nrn := map[string]int{}
		for _, f := range fl {
			nrn[f.Nr]++
		}
		// DLH400: aaa111 an zwei Tagen + ccc333 (flog auch DLH401, zählt mit seinen DLH400-Zeilen); UAL961 einmal
		if code != 200 || len(fl) != 4 || nrn["DLH400"] != 3 || nrn["UAL961"] != 1 || string(m["route"]) != `"FRA-JFK"` || string(m["nummern"]) != `["DLH400","UAL961"]` {
			t.Fatalf("Strecke %s: %d %d %v %s", q, code, len(fl), nrn, m["nummern"])
		}
	}
	// unbekannte Strecke: Gegenrichtung/gleicher Flughafen als Vorschlag
	_, m = hole("?route=JFK-FRA")
	_ = json.Unmarshal(m["routen_vorschlaege"], &rl)
	if string(m["fluege"]) != "[]" || len(rl) != 1 || rl[0].Route != "FRA-JFK" {
		t.Fatalf("Gegenrichtung %+v", rl)
	}
	_, m = hole("?route=MUC-JFK")
	_ = json.Unmarshal(m["routen_vorschlaege"], &rl)
	if len(rl) != 1 || rl[0].Route != "FRA-JFK" {
		t.Fatalf("gleicher Zielflughafen %+v", rl)
	}
	if c, _ := hole("?route=FRA"); c != 400 {
		t.Fatal("halbe Strecke angenommen", c)
	}
	if _, ok := (flugFernAnfrage{Art: "flug", Route: "FRA-JFK"}).pfad(); !ok {
		t.Fatal("Fernanfrage Strecke abgelehnt")
	}
	if _, ok := (flugFernAnfrage{Art: "flug", Route: "fra jfk"}).pfad(); ok {
		t.Fatal("Fernanfrage mit ungeprüfter Strecke angenommen")
	}
	// Weiterleitung: nur geprüfte Nummern
	if _, ok := (flugFernAnfrage{Art: "flug", Nr: "DLH400"}).pfad(); !ok {
		t.Fatal("Fernanfrage abgelehnt")
	}
	if _, ok := (flugFernAnfrage{Art: "flug", Nr: "../x"}).pfad(); ok {
		t.Fatal("Fernanfrage mit ungültiger Nummer angenommen")
	}
}
