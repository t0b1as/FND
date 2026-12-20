package api

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDiagnoseAdresseR988(t *testing.T) {
	alt := diagNameSuchen
	defer func() { diagNameSuchen = alt }()
	diagNameSuchen = func(_ context.Context, ip string) (string, bool) {
		switch ip {
		case "66.249.66.1":
			return "crawl-66-249-66-1.googlebot.com", true
		case "203.0.113.9":
			return "host9.example.net", true
		}
		return "", false
	}
	diagNamenMu.Lock()
	diagNamen = map[string]diagNameEintrag{}
	diagNamenMu.Unlock()

	jetzt := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	var b strings.Builder
	zeile := func(ip string, vorMin int, methode, pfad string, status int, agent string) {
		fmt.Fprintf(&b, "%s - - [%s] \"%s %s HTTP/1.1\" %d 512 \"-\" \"%s\"\n", ip,
			jetzt.Add(-time.Duration(vorMin)*time.Minute).Format("02/Jan/2006:15:04:05 -0700"), methode, pfad, status, agent)
	}
	browser := "Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X) AppleWebKit/605.1.15"
	google := "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"
	// Der Abruf vom 71er: curl mit eingeschleustem VB-Code.
	for i := 0; i < 4; i++ {
		zeile("177.86.166.199", 30, "GET", "/(X(A))/:%E2%80%9D,1)%E2%80%A8%23If%20P=0%E2%80%A8End%20Sub%E2%80%A8Shared%20Sub%20New", 404, "curl/8.5.0")
	}
	for i := 0; i < 20; i++ { // eigener Browser, gewöhnliche Fundus-Seiten
		for _, p := range []string{"/", "/listings", "/listings/9f3a", "/aeronautik", "/api/v1/aeronautik/aufzeichnung/flug?route=BLG-FRA",
			"/static/upload.js", "/settings", "/api/v1/admin/backup/status", "/sitemap.xml", "/BingSiteAuth.xml", "/api/v1/spiele/gravis.zip"} {
			zeile("185.103.193.128", 5, "GET", p, 200, browser)
		}
	}
	zeile("66.249.66.1", 10, "GET", "/listings/9f3a", 200, google)
	zeile("203.0.113.9", 10, "GET", "/listings", 200, google) // falscher Googlebot
	zeile("198.51.100.7", 8, "GET", "/.env", 200, "python-requests/2.31")
	zeile("198.51.100.8", 8, "GET", "/?file=../../etc/passwd", 200, "curl/8.5.0") // Muster nur im Parameter
	for i := 0; i < 6; i++ {
		zeile("198.51.100.9", 7, "POST", "/api/v1/auth/login", 401, browser)
	}
	zeile("10.10.11.98", 3, "GET", "/settings", 200, browser)
	pfad := filepath.Join(t.TempDir(), "access.log")
	if err := os.WriteFile(pfad, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	z := diagZugriffeLesenFuer(pfad, jetzt, "185.103.193.128", time.Second)
	urteil := map[string]diagIP{}
	for _, e := range z.IPs {
		urteil[e.IP] = e
	}
	pruefe := func(ip, stufe, teil string) {
		t.Helper()
		e := urteil[ip]
		if e.Stufe != stufe || !strings.Contains(e.Urteil, teil) {
			t.Errorf("%s: %q / %q – erwartet %q / …%s…", ip, e.Stufe, e.Urteil, stufe, teil)
		}
	}
	pruefe("177.86.166.199", "gelb", "Schwachstellensuche")
	pruefe("185.103.193.128", "gruen", "du selbst")
	pruefe("66.249.66.1", "gruen", "Google (bestätigt)")
	pruefe("203.0.113.9", "gelb", "gibt sich als Google aus")
	pruefe("198.51.100.7", "rot", "mit Erfolg")
	pruefe("198.51.100.8", "gelb", "alles abgewiesen")
	pruefe("198.51.100.9", "rot", "Passwort-Raten")
	pruefe("10.10.11.98", "gruen", "eigenes Netz")
	if urteil["185.103.193.128"].Verdacht != 0 {
		t.Errorf("gewöhnliche Fundus-Seiten gelten als verdächtig: %d", urteil["185.103.193.128"].Verdacht)
	}
	hinweise := diagBewerten(diagProbe{}, nil, nil, z, nil, false, false, false, 0)
	rot := 0
	for _, h := range hinweise {
		if h.Stufe == "rot" && strings.Contains(h.Text, "Adresse 198.51.100.") {
			rot++
		}
		if strings.Contains(h.Text, "stellt") && strings.Contains(h.Text, "185.103.193.128") {
			t.Errorf("eigene Adresse als auffällig gemeldet: %s", h.Text)
		}
	}
	if rot != 2 {
		t.Errorf("rote Hinweise: %d", rot)
	}

	a := diagAdresseLesen(pfad, "177.86.166.199", false)
	if a.Anfragen != 4 || len(a.Muster) != 1 || a.Muster[0].Name != "Code einschleusen (ASP.NET)" || a.Muster[0].Erfolg != 0 || a.Stufe != "gelb" {
		t.Fatalf("Einzelansicht: %+v", a)
	}
	if len(a.Zeilen) != 4 || !strings.Contains(a.Zeilen[0].Pfad, "End Sub") || a.Programme[0].Pfad != "curl/8.5.0" || a.ProtokollAb == 0 {
		t.Fatalf("Zeilen: %+v %+v", a.Zeilen, a.Programme)
	}
	if e := diagAdresseLesen(pfad, "192.0.2.200", false); e.Anfragen != 0 || !strings.Contains(e.Urteil, "keine Anfragen") {
		t.Fatalf("unbekannte Adresse: %+v", e)
	}
	// Adresse, die nur Vorsatz einer anderen ist, darf nicht mitgezählt werden.
	if e := diagAdresseLesen(pfad, "198.51.100.", false); e.Anfragen != 0 {
		t.Fatalf("Vorsatz gezählt: %d", e.Anfragen)
	}
}
