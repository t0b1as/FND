package api

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fundus/node/internal/config"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func TestDiagnoseR979(t *testing.T) {
	jetzt := time.Date(2026, 12, 19, 13, 0, 0, 0, time.Local)
	z := func(vor time.Duration, ip, zeile string, status int) string {
		return fmt.Sprintf("%s - - [%s] \"%s HTTP/1.1\" %d 512 \"-\" \"Agent/1.0\"\n", ip, jetzt.Add(-vor).Format("02/Jan/2006:15:04:05 -0700"), zeile, status)
	}
	var b strings.Builder
	b.WriteString(z(3*time.Hour, "9.9.9.9", "GET /alt", 200)) // älter als eine Stunde: zählt nicht
	b.WriteString(z(10*time.Minute, "127.0.0.1", "GET /api/v1/x", 200))
	for i := 0; i < 400; i++ { // ein Absender mit sehr vielen Anfragen in einer Minute
		b.WriteString(z(5*time.Minute+time.Duration(i)*100*time.Millisecond, "1.2.3.4", "GET /listings?q=a", 200))
	}
	for _, p := range []string{"/wp-login.php", "/.env", "/.git/config", "/phpmyadmin/index.php", "/cgi-bin/luci"} {
		for i := 0; i < 5; i++ {
			b.WriteString(z(20*time.Minute, "5.6.7.8", "GET "+p, 404))
		}
	}
	for i := 0; i < 6; i++ {
		b.WriteString(z(2*time.Minute, "7.7.7.7", "GET /listings/123", 502))
		b.WriteString(z(30*time.Minute, "8.8.8.8", "POST /api/v1/auth/login", 429))
	}
	b.WriteString("kaputte zeile\n")
	pfad := filepath.Join(t.TempDir(), "access.log")
	_ = os.WriteFile(pfad, []byte(b.String()), 0o644)

	r := diagZugriffeLesen(pfad, jetzt)
	if r.Fehler != "" || r.Anfragen != 400+25+12 || r.Adressen != 4 || r.Status["2xx"] != 400 || r.Status["5xx"] != 6 || r.Status["4xx"] != 31 {
		t.Fatalf("Zählung %+v", r.Status)
	}
	if r.IPs[0].IP != "1.2.3.4" || r.IPs[0].Anfragen != 400 || r.KeineAntwort != 6 || len(r.Serverfehler) != 6 || r.Serverfehler[0].Pfad != "/listings/123" {
		t.Fatalf("IPs %+v", r.IPs[0])
	}
	if r.Verdacht != 25 || r.VerdachtIPs != 1 || len(r.VerdachtTop) != 5 || r.VerdachtTop[0].Anzahl != 5 {
		t.Fatalf("Verdacht %d %d %+v", r.Verdacht, r.VerdachtIPs, r.VerdachtTop)
	}
	if len(r.Abgewiesen) != 1 || r.Abgewiesen[0].Status != 429 || r.Abgewiesen[0].Anzahl != 6 {
		t.Fatalf("abgewiesen %+v", r.Abgewiesen)
	}
	summe, spitze := 0, 0
	for _, n := range r.JeMinute {
		summe += n
		if n > spitze {
			spitze = n
		}
	}
	if summe != r.Anfragen || spitze < 300 {
		t.Fatalf("je Minute: Summe %d, Spitze %d", summe, spitze)
	}
	// eigene Seiten gelten nicht als verdächtig
	for _, p := range []string{"/listings/1796582313878937193", "/api/v1/admin/seo", "/sitemap.xml", "/BingSiteAuth.xml", "/static/app.js", "/api/v1/files/thumb/ab12"} {
		if reDiagVerdacht.MatchString(p) {
			t.Fatalf("eigener Pfad als verdächtig gewertet: %s", p)
		}
	}
	if x := diagZugriffeLesen(filepath.Join(t.TempDir(), "fehlt.log"), jetzt); x.Fehler == "" {
		t.Fatal("fehlendes Protokoll nicht gemeldet")
	}

	// Bewertung
	gut := diagProbe{SpeicherMB: 3000, NodeMB: 300, TempC: 50, Last: 0.5, Dateien: 100, Goroutinen: 300}
	h := diagBewerten(gut, nil, nil, diagZugriffe{}, &nodeDisk{FreiGB: 50, FreiProzent: 60}, false, false, false, 0)
	if len(h) != 1 || h[0].Stufe != "gruen" {
		t.Fatalf("ruhiger Node: %+v", h)
	}
	schlecht := diagProbe{SpeicherMB: 90, NodeMB: 3000, TempC: 83, Last: 30, Dateien: 100, SwapMB: 900}
	vor := diagProbe{T: jetzt.Unix() - 60, SpeicherMB: 60, NodeMB: 3100, Last: 4, TempC: 70}
	h = diagBewerten(schlecht, nil, []diagLauf{{Start: time.Now().Unix(), Unsauber: true, LetzteVor: &vor}}, r, &nodeDisk{FreiGB: 1, FreiProzent: 2}, false, true, true, 50)
	alle := ""
	rot := 0
	for _, x := range h {
		alle += x.Text + "\n"
		if x.Stufe == "rot" {
			rot++
		}
	}
	// R980: Speicherverbraucher, Speicher relativ zur Ausstattung, eigenes Netz
	klein := diagProbe{SpeicherMB: 100, GesamtMB: 920, NodeMB: 280, TempC: 50, Last: 1, Prozesse: []diagProz{{Name: "readsb", MB: 310}, {Name: "fundus-node", MB: 280}}}
	vorK := diagProbe{T: jetzt.Unix() - 60, SpeicherMB: 54, GesamtMB: 920, NodeMB: 274, Last: 3.7, TempC: 61, Prozesse: klein.Prozesse}
	eigen := diagZugriffe{Anfragen: 400, IPs: []diagIP{{IP: "10.10.11.98", Anfragen: 390}}}
	hk := diagBewerten(klein, nil, []diagLauf{{Start: time.Now().Unix(), Unsauber: true, Neustart: true, LetzteVor: &vorK, StartSek: 180}}, eigen, nil, false, false, false, 0)
	tk := ""
	for _, x := range hk {
		tk += x.Text + "\n"
	}
	for _, soll := range []string{"Der Pi selbst ist neu gestartet", "readsb 310 MB, fundus-node 280 MB", "friert ein", "100 MB frei von 920 MB", "Kein Auslagerungsspeicher", "Start dauerte 180 Sekunden"} {
		if !strings.Contains(tk, soll) {
			t.Fatalf("Hinweis fehlt: %q in\n%s", soll, tk)
		}
	}
	if strings.Contains(tk, "10.10.11.98") {
		t.Fatalf("eigenes Netz als auffällig gemeldet:\n%s", tk)
	}
	if l := diagProzesse(3); len(l) == 0 || l[0].MB <= 0 || l[0].Name == "" {
		t.Fatalf("Prozessliste leer: %+v", l)
	}
	if !diagEigenesNetz("192.168.1.5") || diagEigenesNetz("1.2.3.4") {
		t.Fatal("eigenes Netz falsch erkannt")
	}
	// R983: geplantes Ende (Astwechsel) ist kein Absturz
	gd := t.TempDir()
	diagMu.Lock()
	diagLaeufe, diagProben, diagBeendet = []diagLauf{{Start: 5}}, []diagProbe{{T: 9}}, false
	diagMu.Unlock()
	DiagnoseGeplantesEnde(gd, "Astwechsel der Chain: Runde 0 vor Runde 2")
	var gdat diagDatei
	gb, _ := os.ReadFile(filepath.Join(gd, "diagnose.json"))
	_ = json.Unmarshal(gb, &gdat)
	if gdat.Laeuft || gdat.Ende != "Astwechsel der Chain: Runde 0 vor Runde 2" || len(gdat.Laeufe) != 1 {
		t.Fatalf("geplantes Ende: %+v", gdat)
	}
	ha := diagBewerten(gut, nil, []diagLauf{{Start: time.Now().Unix() - 900, VorherGrund: "Astwechsel der Chain: a"}, {Start: time.Now().Unix(), VorherGrund: "Astwechsel der Chain: b"}}, diagZugriffe{}, nil, false, false, false, 0)
	if ha[0].Stufe != "rot" || !strings.Contains(ha[0].Text, "2 Neustarts in 24 Stunden wegen eines Astwechsels") {
		t.Fatalf("Astwechsel nicht gemeldet: %+v", ha)
	}
	// R982: Speicherstichprobe und Zeitmarken des Starts
	halte := make([][]byte, 0, 64)
	for i := 0; i < 64; i++ {
		halte = append(halte, make([]byte, 1<<20))
	}
	runtime.GC()
	runtime.GC()
	oben := diagHeapTop(5)
	if len(oben) == 0 || oben[0].MB < 20 || !strings.Contains(oben[0].Stelle, "TestDiagnoseR979") {
		t.Fatalf("Speicherstichprobe: %+v", oben)
	}
	runtime.KeepAlive(halte)
	diagPhasenMu.Lock()
	diagPhasen, diagPhaseZuvor = nil, time.Now().Add(-3*time.Second)
	diagPhasenMu.Unlock()
	DiagnosePhase("Datenbank")
	DiagnosePhase("Chain laden")
	if ph := diagPhasenLesen(); len(ph) != 2 || ph[0].Name != "Datenbank" || ph[0].Sek < 2.9 || ph[0].Sek > 4 || ph[1].Sek > 0.5 {
		t.Fatalf("Zeitmarken %+v", ph)
	}
	lang := diagBewerten(gut, nil, []diagLauf{{Start: time.Now().Unix(), StartSek: 130, Phasen: []diagPhase{{"Datenbank", 4}, {"Chain laden", 96.4}}}}, diagZugriffe{}, nil, false, false, false, 0)
	if !strings.Contains(lang[0].Text, "Am längsten dauerte „Chain laden“ (96 s)") {
		t.Fatalf("längster Abschnitt nicht genannt: %s", lang[0].Text)
	}
	// R981: Speichergrenze des Dienstes, Absturzbericht
	if z := speicherZielMB(407, 678, 904); z != 325 {
		t.Fatal("Marke aus der Bremse", z)
	}
	if speicherZielMB(0, 0, 904) != 361 || speicherZielMB(0, 1000, 0) != 600 || speicherZielMB(0, 0, 16000) != 0 || speicherZielMB(100, 0, 0) != 192 {
		t.Fatal("Marke: Sonderfälle")
	}
	eng := diagProbe{T: jetzt.Unix(), SpeicherMB: 500, GesamtMB: 904, NodeMB: 380, DienstMB: 400, BremseMB: 407, GrenzeMB: 678, Gebremst: 40, Beendet: 2, SwapGes: 900}
	reihe := []diagProbe{{T: jetzt.Unix() - 600, Gebremst: 10}, eng}
	he := diagBewerten(eng, reihe, []diagLauf{{Start: time.Now().Unix(), Unsauber: true, LetzteVor: &eng}}, diagZugriffe{}, nil, false, false, false, 0)
	te := ""
	for _, x := range he {
		te += x.Text + "\n"
	}
	for _, soll := range []string{"vom System beendet – es gibt keinen Absturzbericht", "angerechnet, gebremst wird ab 407 MB", "stößt an die Speichergrenze seines Dienstes: 400 von 407 MB", "30-mal wegen Speicher ausgebremst", "2-mal einen Prozess"} {
		if !strings.Contains(te, soll) {
			t.Fatalf("Hinweis fehlt: %q in\n%s", soll, te)
		}
	}
	hp := diagBewerten(gut, nil, []diagLauf{{Start: time.Now().Unix(), Unsauber: true, Absturz: "panic: runtime error: index out of range [3]\n\ngoroutine 1 [running]:"}}, diagZugriffe{}, nil, false, false, false, 0)
	if !strings.Contains(hp[0].Text, "Programmfehler abgebrochen: panic: runtime error: index out of range [3]") {
		t.Fatalf("Absturzbericht nicht genannt: %s", hp[0].Text)
	}
	ad := t.TempDir()
	_ = os.WriteFile(filepath.Join(ad, "absturz.log"), []byte("fatal error: concurrent map writes\n\ngoroutine 7"), 0o600)
	diagAbsturzVorher = ""
	DiagnoseAbsturzEinrichten(ad)
	if nb, _ := os.ReadFile(filepath.Join(ad, "absturz.log")); !strings.HasPrefix(diagAbsturzVorher, "fatal error: concurrent map writes") || len(nb) != 0 {
		t.Fatalf("Absturzbericht: %q, Datei %d Bytes", diagAbsturzVorher, len(nb))
	}
	if vb, _ := os.ReadFile(filepath.Join(ad, "absturz.log.vorher")); !strings.Contains(string(vb), "goroutine 7") {
		t.Fatal("alter Bericht nicht aufbewahrt")
	}
	for _, soll := range []string{"endete unsauber", "Speicher war fast aufgebraucht", "Unterspannung", "nur noch 90 MB", "83 °C", "überlastet", "Datenträger fast voll", "502/504", "1.2.3.4", "Schwachstellen", "50 Warnungen"} {
		if !strings.Contains(alle, soll) {
			t.Fatalf("Hinweis fehlt: %q in\n%s", soll, alle)
		}
	}
	if rot < 6 {
		t.Fatalf("zu wenige rote Hinweise: %d", rot)
	}

	// Starts: unsauberes Ende wird erkannt, sauberes nicht
	dir := t.TempDir()
	s := &Server{cfg: &config.Config{DataDir: dir}, log: zap.NewNop()}
	alt := diagDatei{Laeuft: true, Laeufe: []diagLauf{{Start: 100, Revision: "R978"}}, Proben: []diagProbe{{T: 500, SpeicherMB: 77}}}
	j, _ := json.Marshal(alt)
	_ = os.WriteFile(s.diagPfad(), j, 0o600)
	diagEinmal = sync.Once{}
	diagMu.Lock()
	diagLaeufe, diagProben, diagBeendet = nil, nil, false
	diagMu.Unlock()
	diagAbsturzVorher = "panic: test"
	s.diagnoseStarten()
	diagAbsturzVorher = ""
	diagMu.Lock()
	l := append([]diagLauf(nil), diagLaeufe...)
	diagMu.Unlock()
	if len(l) != 2 || !l[1].Unsauber || l[1].LetzteVor == nil || l[1].LetzteVor.SpeicherMB != 77 || l[1].Absturz != "panic: test" || l[1].Revision != NodeRevision {
		t.Fatalf("Läufe %+v", l)
	}
	var d diagDatei
	lies := func() {
		bb, _ := os.ReadFile(s.diagPfad())
		d = diagDatei{}
		_ = json.Unmarshal(bb, &d)
	}
	if lies(); !d.Laeuft || len(d.Laeufe) != 2 {
		t.Fatalf("Datei nach Start %+v", d)
	}
	s.diagSichern(false) // sauberes Ende
	if lies(); d.Laeuft {
		t.Fatal("sauberes Ende nicht vermerkt")
	}
	s.diagSichern(true) // die Messschleife darf das nicht mehr überschreiben
	if lies(); d.Laeuft {
		t.Fatal("nach dem Abmelden wieder als laufend vermerkt")
	}

	// Mitschrift des Loggers: nur Warnungen und Fehler, mit Feldern
	vorher := func() int { _, n := DiagnoseLog(); return n }()
	lg := zap.New(zapcore.NewTee(zapcore.NewNopCore(), DiagnoseLogCore())).With(zap.String("teil", "test"))
	lg.Info("unwichtig")
	lg.Warn("Achtung", zap.Int("n", 3))
	lg.Error("kaputt")
	zeilen, n := DiagnoseLog()
	if n != vorher+2 || len(zeilen) < 2 || zeilen[len(zeilen)-2].Text != "Achtung  n=3 teil=test" || zeilen[len(zeilen)-1].Stufe != "error" {
		t.Fatalf("Mitschrift %d %+v", n-vorher, zeilen[len(zeilen)-2:])
	}
}
