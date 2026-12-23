package api

// Diagnose (R979): Was ist mit diesem Node los?
//
// Für einen Pi, der im Internet hängt und unruhig läuft: Der Node misst sich
// alle 30 Sekunden selbst (Last, Speicher, Temperatur, Goroutinen, offene
// Dateien), merkt sich seine Starts und erkennt, wenn der vorige Lauf nicht
// sauber endete (Absturz, vom System beendet, Stromausfall) – samt der letzten
// Messwerte davor. Dazu wertet er das Zugriffsprotokoll von nginx aus: wer
// fragt wie viel, was schlägt fehl, wer sucht nach Schwachstellen.
//
//   GET /api/v1/admin/diagnose   (nur Admin)

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const (
	diagTakt        = 30 * time.Second
	diagProbenMax   = 240 // 2 Stunden im Speicher
	diagProbenDatei = 30  // die letzten 15 Minuten überleben einen Absturz
	diagLogBytes    = 6 << 20
)

var (
	diagZugriffLog = "/var/log/fundus/nginx-access.log"
	diagFehlerLog  = "/var/log/fundus/nginx-error.log"
)

type diagProbe struct {
	T          int64   `json:"t"`
	Last       float64 `json:"last"`        // Load (1 min)
	SpeicherMB int     `json:"speicher_mb"` // frei verfügbar (MemAvailable)
	SwapMB     int     `json:"swap_mb"`     // belegter Auslagerungsspeicher
	NodeMB     int     `json:"node_mb"`     // Arbeitsspeicher des Node-Prozesses, ohne eingeblendete Dateien (R996)
	NodeDateiMB int    `json:"node_datei_mb,omitempty"` // eingeblendete Dateien, vor allem die Chain
	Goroutinen int     `json:"goroutinen"`
	Dateien    int     `json:"dateien"` // offene Dateien/Verbindungen des Nodes
	TempC      float64 `json:"temp_c"`
	Peers      int     `json:"peers"`
	// R980: Wer verbraucht den Speicher? Der Node war es beim 71er nicht.
	GesamtMB int        `json:"gesamt_mb,omitempty"` // eingebauter Arbeitsspeicher
	SwapGes  int        `json:"swap_gesamt_mb"`      // eingerichteter Auslagerungsspeicher
	Druck    float64    `json:"druck"`               // Anteil der letzten 10 s, in dem Programme auf Speicher warteten (%)
	Prozesse []diagProz `json:"prozesse,omitempty"`  // größte Speicherverbraucher
	// R981: Speichergrenzen des Dienstes (systemd/cgroup)
	DienstMB int `json:"dienst_mb,omitempty"` // Verbrauch, wie ihn das System dem Dienst anrechnet (mit Dateipuffer)
	BremseMB int `json:"bremse_mb,omitempty"` // MemoryHigh: ab hier wird der Node ausgebremst
	GrenzeMB int `json:"grenze_mb,omitempty"` // MemoryMax: ab hier wird er beendet
	Gebremst int `json:"gebremst"`            // wie oft die Bremse gegriffen hat
	Beendet  int `json:"beendet"`             // wie oft das System einen Prozess des Dienstes beendet hat
}

type diagProz struct {
	Name string `json:"name"`
	MB   int    `json:"mb"`
	PID  int    `json:"pid"`
}

// diagProzesse: die größten Speicherverbraucher des Systems (RSS).
func diagProzesse(n int) []diagProz {
	eintraege, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var l []diagProz
	for _, e := range eintraege {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/status")
		if err != nil {
			continue
		}
		name, kb := "", 0
		for _, z := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(z, "Name:") {
				name = strings.TrimSpace(z[5:])
			} else if strings.HasPrefix(z, "VmRSS:") {
				if f := strings.Fields(z[6:]); len(f) > 0 {
					kb, _ = strconv.Atoi(f[0])
				}
			} else if strings.HasPrefix(z, "RssFile:") { // R996: eingeblendete Dateien gibt der Kernel jederzeit frei
				if f := strings.Fields(z[8:]); len(f) > 0 {
					n, _ := strconv.Atoi(f[0])
					kb -= n
				}
				break
			}
		}
		if kb >= 8*1024 {
			l = append(l, diagProz{Name: name, MB: kb / 1024, PID: pid})
		}
	}
	sort.Slice(l, func(i, j int) bool {
		if l[i].MB != l[j].MB {
			return l[i].MB > l[j].MB
		}
		return l[i].PID < l[j].PID
	})
	if len(l) > n {
		l = l[:n]
	}
	return l
}

func diagProzText(l []diagProz) string {
	t := make([]string, 0, len(l))
	for _, p := range l {
		t = append(t, fmt.Sprintf("%s %d MB", p.Name, p.MB))
	}
	return strings.Join(t, ", ")
}

type diagLauf struct {
	Start       int64       `json:"start"`
	Revision    string      `json:"revision"`
	Neustart    bool        `json:"system_neustart"` // der Pi selbst war kurz davor gestartet
	Unsauber    bool        `json:"vorher_unsauber"` // der Lauf davor endete ohne Abmeldung
	LetzteT     int64       `json:"letzte_messung,omitempty"`
	LetzteVor   *diagProbe  `json:"letzte_probe,omitempty"`
	Absturz     string      `json:"absturz,omitempty"`      // R981: Absturzbericht des Laufs davor (Anfang)
	VorherGrund string      `json:"vorher_grund,omitempty"` // R983: geplantes Ende des Laufs davor
	StartSek    int         `json:"start_sek,omitempty"`    // R980: so lange brauchte der Node, bis er Anfragen annahm
	Phasen      []diagPhase `json:"phasen,omitempty"`       // R982: was beim Start wie lange dauerte
}

type diagDatei struct {
	Laeuft bool        `json:"laeuft"`
	Laeufe []diagLauf  `json:"laeufe"`
	Proben []diagProbe `json:"proben"`
	Ende   string      `json:"ende,omitempty"` // R983: Grund eines geplanten Endes (z. B. Astwechsel)
}

var (
	diagMu      sync.Mutex
	diagProben  []diagProbe
	diagLaeufe  []diagLauf
	diagEinmal  sync.Once
	diagBeendet bool
)

func (s *Server) diagPfad() string { return filepath.Join(s.cfg.DataDir, "diagnose.json") }

func diagZahl(datei, feld string) int { // "Feld:   123 kB" → 123
	b, err := os.ReadFile(datei)
	if err != nil {
		return -1
	}
	for _, z := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(z, feld+":") {
			f := strings.Fields(z[len(feld)+1:])
			if len(f) > 0 {
				n, _ := strconv.Atoi(f[0])
				return n
			}
		}
	}
	return -1
}

func (s *Server) diagMessen() diagProbe {
	p := diagProbe{T: time.Now().Unix(), Goroutinen: runtime.NumGoroutine(), SpeicherMB: -1, NodeMB: -1, Dateien: -1}
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			p.Last, _ = strconv.ParseFloat(f[0], 64)
		}
	}
	if n := diagZahl("/proc/meminfo", "MemAvailable"); n >= 0 {
		p.SpeicherMB = n / 1024
	}
	if n := diagZahl("/proc/meminfo", "MemTotal"); n > 0 {
		p.GesamtMB = n / 1024
	}
	if ges, frei := diagZahl("/proc/meminfo", "SwapTotal"), diagZahl("/proc/meminfo", "SwapFree"); ges > 0 && frei >= 0 {
		p.SwapMB, p.SwapGes = (ges-frei)/1024, ges/1024
	}
	// PSI: "some avg10=1.23 avg60=… " – wie lange Programme auf Speicher warten mussten
	if b, err := os.ReadFile("/proc/pressure/memory"); err == nil {
		if m := reDiagDruck.FindSubmatch(b); m != nil {
			p.Druck, _ = strconv.ParseFloat(string(m[1]), 64)
		}
	}
	p.Prozesse = diagProzesse(6)
	if cg := diagCgroup(); cg != "" {
		if n := diagCgroupMB(cg, "memory.current"); n > 0 {
			p.DienstMB = n
		}
		if n := diagCgroupMB(cg, "memory.high"); n > 0 {
			p.BremseMB = n
		}
		if n := diagCgroupMB(cg, "memory.max"); n > 0 {
			p.GrenzeMB = n
		}
		e := diagCgroupEreignisse(cg)
		p.Gebremst, p.Beendet = e["high"], e["oom_kill"]
	}
	if n := diagZahl("/proc/self/status", "VmRSS"); n >= 0 {
		// R996: ohne eingeblendete Dateien. Die Chain-Datenbank liegt als Datei
		// im Adressraum; was davon gelesen wurde, zählte als Verbrauch, obwohl
		// der Kernel es bei Bedarf sofort freigibt.
		if f := diagZahl("/proc/self/status", "RssFile"); f > 0 {
			p.NodeDateiMB = f / 1024
			n -= f
		}
		p.NodeMB = n / 1024
	}
	if d, err := os.ReadDir("/proc/self/fd"); err == nil {
		p.Dateien = len(d)
	}
	if b, err := os.ReadFile("/sys/class/thermal/thermal_zone0/temp"); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
			p.TempC = float64(n/100) / 10
		}
	}
	if s.node != nil {
		p.Peers = len(s.node.Peers())
	}
	return p
}

// diagnoseStarten: beim Start des Servers. Merkt sich den Start, erkennt einen
// unsauber beendeten Vorlauf und misst von da an regelmäßig.
func (s *Server) diagnoseStarten() {
	if s.cfg == nil || s.cfg.DataDir == "" {
		return
	}
	diagEinmal.Do(func() {
		var d diagDatei
		if b, err := os.ReadFile(s.diagPfad()); err == nil {
			_ = json.Unmarshal(b, &d)
		}
		// R980: Der Start zählt ab dem Prozessbeginn, nicht ab dem Moment, in dem
		// der Server Anfragen annimmt – dazwischen lädt der Node die Chain.
		anlauf := time.Since(processStart).Seconds()
		lauf := diagLauf{Start: processStart.Unix(), Revision: NodeRevision, Unsauber: d.Laeuft, StartSek: int(anlauf)}
		if b, err := os.ReadFile("/proc/uptime"); err == nil {
			if f := strings.Fields(string(b)); len(f) > 0 {
				sek, _ := strconv.ParseFloat(f[0], 64)
				lauf.Neustart = sek > 0 && sek-anlauf < 180 // der Pi lief beim Prozessbeginn erst seit kurzem
			}
		}
		lauf.VorherGrund = d.Ende
		DiagnosePhase("bis zur ersten Anfrage")
		lauf.Phasen = diagPhasenLesen()
		if d.Laeuft && diagAbsturzVorher != "" {
			lauf.Absturz = truncate(diagAbsturzVorher, 3000)
		}
		if n := len(d.Proben); d.Laeuft && n > 0 {
			letzte := d.Proben[n-1]
			lauf.LetzteT, lauf.LetzteVor = letzte.T, &letzte
		}
		diagMu.Lock()
		diagLaeufe = append(d.Laeufe, lauf)
		if len(diagLaeufe) > 40 {
			diagLaeufe = diagLaeufe[len(diagLaeufe)-40:]
		}
		diagMu.Unlock()
		s.diagSichern(true)
		go func() {
			defer func() { _ = recover() }()
			n := 0
			for {
				p := s.diagMessen()
				diagMu.Lock()
				diagProben = append(diagProben, p)
				if len(diagProben) > diagProbenMax {
					diagProben = diagProben[len(diagProben)-diagProbenMax:]
				}
				diagMu.Unlock()
				// R980: jede Messung auf die Platte – beim 71er lagen zwischen
				// letzter Messung und Ausfall mehrere Minuten.
				s.diagSichern(true)
				s.diagSpeicherAbbild(p) // R982
				if n++; p.GesamtMB > 0 && p.SpeicherMB >= 0 && p.SpeicherMB*100 < p.GesamtMB*12 && n%4 == 1 && s.log != nil {
					s.log.Warn("Arbeitsspeicher knapp", zap.Int("frei_mb", p.SpeicherMB), zap.Int("gesamt_mb", p.GesamtMB),
						zap.Float64("last", p.Last), zap.String("groesste", diagProzText(p.Prozesse)))
				}
				time.Sleep(diagTakt)
			}
		}()
	})
}

func (s *Server) diagSichern(laeuft bool) {
	if s.cfg == nil || s.cfg.DataDir == "" {
		return
	}
	diagMu.Lock()
	if !laeuft {
		diagBeendet = true // danach schreibt die Messschleife nicht mehr "läuft"
	} else if diagBeendet {
		diagMu.Unlock()
		return
	}
	d := diagDatei{Laeuft: laeuft, Laeufe: diagLaeufe, Proben: diagProben}
	if len(d.Proben) > diagProbenDatei {
		d.Proben = d.Proben[len(d.Proben)-diagProbenDatei:]
	}
	b, _ := json.Marshal(d)
	diagMu.Unlock()
	if len(d.Laeufe) == 0 {
		return // Diagnose läuft nicht (z. B. im Test)
	}
	tmp := s.diagPfad() + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, s.diagPfad())
	}
}

// DiagnoseGeplantesEnde: Der Node beendet sich gleich absichtlich (Astwechsel,
// Wiederherstellung). Vermerkt das, damit der nächste Start es nicht als
// Absturz zählt, sondern den Grund nennt (R983).
func DiagnoseGeplantesEnde(dataDir, grund string) {
	if dataDir == "" {
		return
	}
	diagMu.Lock()
	diagBeendet = true
	d := diagDatei{Laeuft: false, Laeufe: diagLaeufe, Proben: diagProben, Ende: grund}
	if len(d.Proben) > diagProbenDatei {
		d.Proben = d.Proben[len(d.Proben)-diagProbenDatei:]
	}
	diagMu.Unlock()
	pfad := filepath.Join(dataDir, "diagnose.json")
	if len(d.Laeufe) == 0 { // Messung lief noch nicht: vorhandene Datei fortschreiben
		if b, err := os.ReadFile(pfad); err == nil {
			var alt diagDatei
			if json.Unmarshal(b, &alt) == nil {
				d.Laeufe, d.Proben = alt.Laeufe, alt.Proben
			}
		}
	}
	if b, err := json.Marshal(d); err == nil {
		if os.WriteFile(pfad+".tmp", b, 0o600) == nil {
			_ = os.Rename(pfad+".tmp", pfad)
		}
	}
}

// ── Zugriffsprotokoll ────────────────────────────────────────────────────────

var reDiagDruck = regexp.MustCompile(`some avg10=([0-9.]+)`)

var (
	reDiagZeile = regexp.MustCompile(`^(\S+) \S+ \S+ \[([^\]]+)\] "(\S+) (\S+)[^"]*" (\d{3}) (\d+|-) "[^"]*" "([^"]*)"`)
	// Anfragen, die kein Fundus-Nutzer stellt: Suche nach bekannten Lücken fremder Software
	reDiagVerdacht = regexp.MustCompile(`(?i)(\.php|\.asp|\.jsp|\.cgi|\.env|\.git|\.aws|\.ssh|\.sql|\.bak|wp-|wordpress|phpmyadmin|/cgi-bin|/vendor/|/actuator|/boaform|/hnap1|/solr|/jenkins|/owa/|/autodiscover|etc/passwd|\.\./|%2e%2e|union.+select|<script|/shell|/setup\.|/config\.|xmlrpc|/manager/html|/telescope|/_ignition|/druid|/geoserver)`)
)

type diagIP struct {
	IP        string `json:"ip"`
	Anfragen  int    `json:"anfragen"`
	Fehler4   int    `json:"fehler_4xx"`
	Fehler5   int    `json:"fehler_5xx"`
	Verdacht  int    `json:"verdaechtig"`
	Gedrosset int    `json:"gedrosselt"` // 429
	Agent     string `json:"agent"`
	Letzte    int64  `json:"letzte"`
	Stufe     string `json:"stufe"`  // R988: rot/gelb/gruen/""
	Urteil    string `json:"urteil"` // R988: Einordnung in Worten
	Name      string `json:"name,omitempty"`
}

type diagPfadZahl struct {
	Pfad   string `json:"pfad"`
	Anzahl int    `json:"anzahl"`
	Status int    `json:"status,omitempty"`
}

type diagFehlerZeile struct {
	T      int64  `json:"t"`
	IP     string `json:"ip"`
	Pfad   string `json:"pfad"`
	Status int    `json:"status"`
}

type diagZugriffe struct {
	Fehler       string            `json:"fehler,omitempty"` // Protokoll nicht lesbar
	Von          int64             `json:"von"`
	Bis          int64             `json:"bis"`
	Anfragen     int               `json:"anfragen"`
	JeMinute     []int             `json:"je_minute"`        // letzte 60 Minuten
	FehlerMinute []int             `json:"fehler_je_minute"` // 5xx
	Status       map[string]int    `json:"status"`
	Adressen     int               `json:"adressen"`
	IPs          []diagIP          `json:"ips"`
	Verdacht     int               `json:"verdaechtig"`
	VerdachtIPs  int               `json:"verdaechtig_adressen"`
	VerdachtTop  []diagPfadZahl    `json:"verdaechtig_pfade"`
	Abgewiesen   []diagPfadZahl    `json:"abgewiesen"`    // 401/403/429 nach Pfad
	Serverfehler []diagFehlerZeile `json:"serverfehler"`  // letzte 5xx
	KeineAntwort int               `json:"keine_antwort"` // 502/504: Node antwortete nicht
}

func diagPfadKurz(p string) string {
	if i := strings.IndexByte(p, '?'); i >= 0 {
		p = p[:i]
	}
	if len(p) > 90 {
		p = p[:90] + "…"
	}
	return p
}

// diagZugriffeLesen wertet das Ende des Zugriffsprotokolls aus (letzte Stunde).
func diagZugriffeLesen(pfad string, jetzt time.Time) diagZugriffe {
	return diagZugriffeLesenFuer(pfad, jetzt, "", 0)
}

// diagZugriffeLesenFuer: wie oben, mit Einordnung je Adresse (R988). selbst =
// Adresse des Fragenden; nameDauer = wie lange Namen erfragt werden dürfen.
func diagZugriffeLesenFuer(pfad string, jetzt time.Time, selbst string, nameDauer time.Duration) diagZugriffe {
	z := diagZugriffe{JeMinute: make([]int, 60), FehlerMinute: make([]int, 60), Status: map[string]int{}}
	f, err := os.Open(pfad)
	if err != nil {
		z.Fehler = "Zugriffsprotokoll nicht lesbar: " + err.Error()
		return z
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > diagLogBytes {
		_, _ = f.Seek(st.Size()-diagLogBytes, io.SeekStart)
	}
	ab := jetzt.Add(-time.Hour)
	ips := map[string]*diagIP{}
	bilder := map[string]*diagBild{}
	verdacht := map[string]int{}
	abgew := map[string]*diagPfadZahl{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		m := reDiagZeile.FindSubmatch(sc.Bytes())
		if m == nil {
			continue
		}
		t, err := time.Parse("02/Jan/2006:15:04:05 -0700", string(m[2]))
		if err != nil || t.Before(ab) || t.After(jetzt.Add(time.Minute)) {
			continue
		}
		ip, pfad, agent := string(m[1]), string(m[4]), string(m[7])
		methode := string(m[3])
		status, _ := strconv.Atoi(string(m[5]))
		if ip == "127.0.0.1" || ip == "::1" {
			continue // der Node fragt sich selbst
		}
		if z.Von == 0 {
			z.Von = t.Unix()
		}
		z.Bis = t.Unix()
		z.Anfragen++
		min := 59 - int(jetzt.Sub(t)/time.Minute)
		if min < 0 {
			min = 0
		} else if min > 59 {
			min = 59
		}
		z.JeMinute[min]++
		z.Status[fmt.Sprintf("%dxx", status/100)]++
		e := ips[ip]
		if e == nil {
			e = &diagIP{IP: ip, Agent: truncate(agent, 90)}
			ips[ip] = e
		}
		e.Anfragen++
		e.Letzte = t.Unix()
		if bilder[ip] == nil {
			bilder[ip] = &diagBild{IP: ip}
		}
		treffer := bilder[ip].diagZaehlen(methode, pfad, status)
		switch {
		case status >= 500:
			e.Fehler5++
			z.FehlerMinute[min]++
			if status == 502 || status == 504 {
				z.KeineAntwort++
			}
			z.Serverfehler = append(z.Serverfehler, diagFehlerZeile{T: t.Unix(), IP: ip, Pfad: diagPfadKurz(pfad), Status: status})
		case status >= 400:
			e.Fehler4++
		}
		if status == 429 {
			e.Gedrosset++
		}
		if status == 401 || status == 403 || status == 429 {
			k := strconv.Itoa(status) + " " + diagPfadKurz(pfad)
			if abgew[k] == nil {
				abgew[k] = &diagPfadZahl{Pfad: diagPfadKurz(pfad), Status: status}
			}
			abgew[k].Anzahl++
		}
		if len(treffer) > 0 || reDiagVerdacht.MatchString(pfad) {
			e.Verdacht++
			z.Verdacht++
			verdacht[diagPfadKurz(pfad)]++
		}
	}
	z.Adressen = len(ips)
	for _, e := range ips {
		z.IPs = append(z.IPs, *e)
		if e.Verdacht > 0 {
			z.VerdachtIPs++
		}
	}
	sort.Slice(z.IPs, func(i, j int) bool {
		if z.IPs[i].Anfragen != z.IPs[j].Anfragen {
			return z.IPs[i].Anfragen > z.IPs[j].Anfragen
		}
		return z.IPs[i].IP < z.IPs[j].IP
	})
	// R988: Auffällige Adressen nicht hinter den häufigen verstecken – wer nur
	// vier Anfragen stellt, aber alle vier Angriffsversuche sind, gehört in
	// die Liste.
	if len(z.IPs) > 15 {
		kopf := append([]diagIP(nil), z.IPs[:15]...)
		for _, e := range z.IPs[15:] {
			if b := bilder[e.IP]; b != nil && (b.Verdacht > 0 || b.AnmeldungFehl > 0 || b.AdminFehl > 0) && len(kopf) < 40 {
				kopf = append(kopf, e)
			}
		}
		z.IPs = kopf
	}
	diagIPsEinordnen(z.IPs, bilder, selbst, nameDauer)
	for p, n := range verdacht {
		z.VerdachtTop = append(z.VerdachtTop, diagPfadZahl{Pfad: p, Anzahl: n})
	}
	sort.Slice(z.VerdachtTop, func(i, j int) bool {
		if z.VerdachtTop[i].Anzahl != z.VerdachtTop[j].Anzahl {
			return z.VerdachtTop[i].Anzahl > z.VerdachtTop[j].Anzahl
		}
		return z.VerdachtTop[i].Pfad < z.VerdachtTop[j].Pfad
	})
	if len(z.VerdachtTop) > 10 {
		z.VerdachtTop = z.VerdachtTop[:10]
	}
	for _, a := range abgew {
		z.Abgewiesen = append(z.Abgewiesen, *a)
	}
	sort.Slice(z.Abgewiesen, func(i, j int) bool {
		if z.Abgewiesen[i].Anzahl != z.Abgewiesen[j].Anzahl {
			return z.Abgewiesen[i].Anzahl > z.Abgewiesen[j].Anzahl
		}
		return z.Abgewiesen[i].Pfad < z.Abgewiesen[j].Pfad
	})
	if len(z.Abgewiesen) > 10 {
		z.Abgewiesen = z.Abgewiesen[:10]
	}
	if n := len(z.Serverfehler); n > 15 {
		z.Serverfehler = z.Serverfehler[n-15:]
	}
	return z
}

// diagEnde: die letzten Zeilen einer Textdatei.
func diagEnde(pfad string, zeilen int) []string {
	f, err := os.Open(pfad)
	if err != nil {
		return nil
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > 64*1024 {
		_, _ = f.Seek(st.Size()-64*1024, io.SeekStart)
	}
	b, _ := io.ReadAll(f)
	l := bytes.Split(bytes.TrimSpace(b), []byte("\n"))
	if len(l) > zeilen {
		l = l[len(l)-zeilen:]
	}
	out := make([]string, 0, len(l))
	for _, z := range l {
		if len(z) > 0 {
			out = append(out, truncate(string(z), 320))
		}
	}
	return out
}

// diagUnterspannung: Raspberry Pi – "throttled"-Wort der Firmware.
// Bit 0: jetzt Unterspannung, Bit 16: seit dem Start vorgekommen; Bit 2/18: gedrosselt.
func diagUnterspannung() (jetzt, vorgekommen, gedrosselt, bekannt bool) {
	wort := ""
	if b, err := os.ReadFile("/sys/devices/platform/soc/soc:firmware/get_throttled"); err == nil {
		wort = strings.TrimSpace(string(b))
	} else if out, err := diagBefehl("vcgencmd", "get_throttled"); err == nil { // "throttled=0x50000"
		if i := strings.Index(out, "="); i >= 0 {
			wort = strings.TrimSpace(out[i+1:])
		}
	}
	if wort != "" {
		if n, err := strconv.ParseUint(strings.TrimPrefix(wort, "0x"), 16, 64); err == nil {
			return n&1 != 0, n&(1<<16) != 0, n&(1<<2|1<<18) != 0, true
		}
	}
	// neuere Kernel: Spannungswächter als hwmon-Gerät (meldet nur "jetzt")
	if l, _ := filepath.Glob("/sys/class/hwmon/hwmon*/in0_lcrit_alarm"); len(l) > 0 {
		if b, err := os.ReadFile(l[0]); err == nil {
			return strings.TrimSpace(string(b)) == "1", false, false, true
		}
	}
	return
}

func diagBefehl(name string, arg ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, arg...).Output()
	return string(out), err
}

func diagEigenesNetz(ip string) bool {
	a := net.ParseIP(ip)
	return a != nil && (a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast())
}

type diagHinweis struct {
	Stufe string `json:"stufe"` // "rot" | "gelb" | "gruen"
	Text  string `json:"text"`
}

// diagBewerten: was auffällt, in Worten – das Wichtigste zuerst.
func diagBewerten(p diagProbe, proben []diagProbe, laeufe []diagLauf, z diagZugriffe, platte *nodeDisk, uJetzt, uWar, gedrosselt bool, logFehler int) []diagHinweis {
	var h []diagHinweis
	rot := func(f string, a ...any) { h = append(h, diagHinweis{"rot", fmt.Sprintf(f, a...)}) }
	gelb := func(f string, a ...any) { h = append(h, diagHinweis{"gelb", fmt.Sprintf(f, a...)}) }
	uhr := func(t int64) string { return time.Unix(t, 0).Format("02.01. 15:04") }

	// Läufe: unsaubere Enden in den letzten 24 Stunden
	unsauber, neustarts := 0, 0
	seit := time.Now().Add(-24 * time.Hour).Unix()
	for _, l := range laeufe {
		if l.Start >= seit {
			neustarts++
			if l.Unsauber {
				unsauber++
			}
		}
	}
	if n := len(laeufe); n > 0 && laeufe[n-1].Unsauber {
		l := laeufe[n-1]
		grund := "Der Node-Prozess wurde vom System beendet – es gibt keinen Absturzbericht, also war es kein Programmfehler (typisch: Speichergrenze des Dienstes überschritten)."
		if l.Absturz != "" {
			erste := strings.TrimSpace(strings.SplitN(l.Absturz, "\n", 2)[0])
			grund = "Der Node ist mit einem Programmfehler abgebrochen: " + truncate(erste, 200) + " (ganzer Bericht unter „Starts“)."
		}
		if l.Neustart {
			grund = "Der Pi selbst ist neu gestartet (Stromausfall, Unterspannung oder Neustart des Systems)."
		}
		zusatz := ""
		if v := l.LetzteVor; v != nil {
			zusatz = fmt.Sprintf(" Letzte Messung davor (%s): %d MB Speicher frei, Node %d MB, Last %.1f, %.0f °C.", uhr(v.T), v.SpeicherMB, v.NodeMB, v.Last, v.TempC)
			if len(v.Prozesse) > 0 {
				zusatz += " Größte Speicherverbraucher: " + diagProzText(v.Prozesse) + "."
			}
			if v.BremseMB > 0 && v.DienstMB > 0 {
				zusatz += fmt.Sprintf(" Dem Dienst waren %d MB angerechnet, gebremst wird ab %d MB (bis dahin %d-mal).", v.DienstMB, v.BremseMB, v.Gebremst)
			}
			knapp := v.SpeicherMB >= 0 && (v.SpeicherMB < 150 || v.GesamtMB > 0 && v.SpeicherMB*100 < v.GesamtMB*12)
			switch {
			case knapp && !l.Neustart:
				zusatz += " Der Speicher war fast aufgebraucht – wahrscheinlich hat das System den Node deshalb beendet."
			case knapp:
				zusatz += " Der Speicher war fast aufgebraucht – ein Pi ohne freien Speicher friert ein und muss neu gestartet werden."
			case v.Last > 2*float64(runtime.NumCPU()):
				zusatz += " Der Pi war kurz davor stark überlastet."
			}
		}
		rot("Der vorige Lauf endete unsauber. %s%s", grund, zusatz)
	}
	astwechsel := 0
	for _, l := range laeufe {
		if l.Start >= seit && strings.HasPrefix(l.VorherGrund, "Astwechsel") {
			astwechsel++
		}
	}
	if astwechsel >= 2 {
		rot("%d Neustarts in 24 Stunden wegen eines Astwechsels der Chain: Dieser Node hat mehrfach allein weitergebaut und musste sich danach dem Stand der anderen anschließen. Das passiert, wenn er die anderen Nodes nicht erreicht.", astwechsel)
	} else if n := len(laeufe); n > 0 && laeufe[n-1].VorherGrund != "" {
		gelb("Der vorige Lauf wurde geplant beendet: %s", truncate(laeufe[n-1].VorherGrund, 240))
	}
	if unsauber >= 2 {
		rot("%d unsaubere Enden in den letzten 24 Stunden (bei %d Starts).", unsauber, neustarts)
	} else if neustarts >= 4 {
		gelb("%d Starts in den letzten 24 Stunden.", neustarts)
	}
	if uJetzt {
		rot("Unterspannung: Das Netzteil liefert gerade zu wenig. Das führt zu Abstürzen und beschädigten Daten.")
	} else if uWar {
		rot("Unterspannung ist seit dem Start des Pi vorgekommen – Netzteil und Kabel prüfen.")
	}
	if gedrosselt {
		gelb("Der Pi hat seine Leistung gedrosselt (Hitze oder Unterspannung).")
	}
	von := ""
	if p.GesamtMB > 0 {
		von = fmt.Sprintf(" von %d MB", p.GesamtMB)
	}
	wer := ""
	if len(p.Prozesse) > 0 {
		wer = " Größte Verbraucher: " + diagProzText(p.Prozesse) + "."
	}
	if p.SpeicherMB >= 0 && (p.SpeicherMB < 150 || p.GesamtMB > 0 && p.SpeicherMB*100 < p.GesamtMB*12) {
		rot("Arbeitsspeicher fast voll: nur noch %d MB frei%s.%s", p.SpeicherMB, von, wer)
	} else if p.SpeicherMB >= 0 && (p.SpeicherMB < 400 && p.GesamtMB == 0 || p.GesamtMB > 0 && p.SpeicherMB*100 < p.GesamtMB*25) {
		gelb("Arbeitsspeicher knapp: %d MB frei%s.%s", p.SpeicherMB, von, wer)
	}
	// R981: Speichergrenze des Dienstes
	if p.BremseMB > 0 && p.DienstMB*100 >= p.BremseMB*92 {
		rot("Der Node stößt an die Speichergrenze seines Dienstes: %d von %d MB. Ab dieser Marke bremst das System ihn aus – er antwortet dann kaum noch.", p.DienstMB, p.BremseMB)
	} else if p.BremseMB > 0 && p.DienstMB*100 >= p.BremseMB*80 {
		gelb("Der Node nähert sich der Speichergrenze seines Dienstes: %d von %d MB.", p.DienstMB, p.BremseMB)
	}
	if n := len(proben); n >= 2 && p.Gebremst > proben[0].Gebremst {
		rot("Das System hat den Node in den letzten %d Minuten %d-mal wegen Speicher ausgebremst.", (p.T-proben[0].T)/60+1, p.Gebremst-proben[0].Gebremst)
	}
	if p.Beendet > 0 {
		rot("Das System hat %d-mal einen Prozess des Dienstes wegen der Speichergrenze (%d MB) beendet.", p.Beendet, p.GrenzeMB)
	}
	if p.Druck >= 10 {
		rot("Speicherdruck: Programme mussten zuletzt %.0f %% der Zeit auf Speicher warten – der Pi steht kurz vor dem Einfrieren.", p.Druck)
	} else if p.Druck >= 2 {
		gelb("Speicherdruck: Programme warten zeitweise auf Speicher (%.1f %%).", p.Druck)
	}
	if p.GesamtMB > 0 && p.GesamtMB <= 2100 && p.SwapGes == 0 {
		gelb("Kein Auslagerungsspeicher eingerichtet (%d MB Arbeitsspeicher). Läuft der Speicher voll, friert der Pi ein, statt nur langsamer zu werden.", p.GesamtMB)
	}
	if n := len(laeufe); n > 0 && laeufe[n-1].StartSek > 90 {
		laengste := diagPhase{}
		for _, ph := range laeufe[n-1].Phasen {
			if ph.Sek > laengste.Sek {
				laengste = ph
			}
		}
		wo := ""
		if laengste.Sek >= 5 {
			wo = fmt.Sprintf(" Am längsten dauerte „%s“ (%.0f s).", laengste.Name, laengste.Sek)
		}
		gelb("Der Start dauerte %d Sekunden – so lange nahm der Node keine Anfragen an (502).%s", laeufe[n-1].StartSek, wo)
	}
	if p.SwapMB > 200 {
		gelb("%d MB ausgelagert (Swap) – der Pi wird dadurch sehr langsam.", p.SwapMB)
	}
	if p.TempC >= 80 {
		rot("Temperatur %.0f °C – der Pi drosselt oder schaltet ab.", p.TempC)
	} else if p.TempC >= 70 {
		gelb("Temperatur %.0f °C.", p.TempC)
	}
	if kerne := float64(runtime.NumCPU()); p.Last > 2*kerne {
		rot("Last %.1f bei %d Kernen – der Pi ist überlastet.", p.Last, runtime.NumCPU())
	} else if p.Last > kerne {
		gelb("Last %.1f bei %d Kernen.", p.Last, runtime.NumCPU())
	}
	if platte != nil && platte.FreiProzent < 5 {
		rot("Datenträger fast voll: %.1f GB frei (%.0f %%).", platte.FreiGB, platte.FreiProzent)
	} else if platte != nil && platte.FreiProzent < 15 {
		gelb("Datenträger: %.1f GB frei (%.0f %%).", platte.FreiGB, platte.FreiProzent)
	}
	// Wachstum über die Messreihe: ein Leck zeigt sich als stetiger Anstieg
	if n := len(proben); n >= 40 {
		a, b := proben[0], proben[n-1]
		min := float64(b.T-a.T) / 60
		if a.NodeMB > 0 && b.NodeMB > a.NodeMB+150 && float64(b.NodeMB) > 1.4*float64(a.NodeMB) {
			gelb("Der Node-Prozess ist in %.0f Minuten von %d auf %d MB gewachsen.", min, a.NodeMB, b.NodeMB)
		}
		if a.Goroutinen > 0 && b.Goroutinen > 2*a.Goroutinen && b.Goroutinen > a.Goroutinen+500 {
			gelb("Die Zahl der Goroutinen ist in %.0f Minuten von %d auf %d gestiegen.", min, a.Goroutinen, b.Goroutinen)
		}
		if a.Dateien > 0 && b.Dateien > 2*a.Dateien && b.Dateien > a.Dateien+300 {
			gelb("Offene Dateien/Verbindungen: in %.0f Minuten von %d auf %d gestiegen.", min, a.Dateien, b.Dateien)
		}
	}
	if p.Dateien > 3000 {
		rot("%d offene Dateien/Verbindungen – nahe an der Grenze des Systems.", p.Dateien)
	}
	// Zugriffe
	if z.Fehler != "" {
		gelb("%s", z.Fehler)
	}
	if z.KeineAntwort >= 5 {
		rot("%d Anfragen in der letzten Stunde blieben ohne Antwort des Nodes (502/504).", z.KeineAntwort)
	} else if z.KeineAntwort > 0 {
		gelb("%d Anfragen ohne Antwort des Nodes (502/504) – z. B. während eines Neustarts.", z.KeineAntwort)
	}
	// R988: Adressen, bei denen ein Angriffsversuch Erfolg hatte oder die
	// Passwörter raten, stehen ganz oben.
	for _, e := range z.IPs {
		if e.Stufe == "rot" {
			rot("Adresse %s: %s. In der Tabelle „Zugriffe“ auf die Adresse klicken.", e.IP, e.Urteil)
		}
	}
	if len(z.IPs) > 0 && z.Anfragen >= 300 {
		// eine Adresse aus dem eigenen Netz ist der Betreiber selbst (R980)
		if e := z.IPs[0]; e.Anfragen*100/z.Anfragen >= 50 && !diagEigenesNetz(e.IP) && !strings.HasPrefix(e.Urteil, "du selbst") {
			gelb("Eine Adresse (%s) stellt %d %% aller Anfragen der letzten Stunde (%d).", e.IP, e.Anfragen*100/z.Anfragen, e.Anfragen)
		}
	}
	spitze := 0
	for _, n := range z.JeMinute {
		if n > spitze {
			spitze = n
		}
	}
	if spitze >= 600 {
		rot("Bis zu %d Anfragen in einer Minute – das ist eine Überlastung von außen.", spitze)
	} else if spitze >= 240 {
		gelb("Bis zu %d Anfragen in einer Minute.", spitze)
	}
	if z.Verdacht >= 20 {
		gelb("%d Anfragen von %d Adressen suchen nach Schwachstellen fremder Software (WordPress, PHP, Konfigurationsdateien …). Das ist im Internet üblich und trifft Fundus nicht, kostet aber Rechenzeit.", z.Verdacht, z.VerdachtIPs)
	}
	if logFehler >= 20 {
		gelb("%d Warnungen und Fehler im Protokoll des Nodes seit dem Start.", logFehler)
	}
	if len(h) == 0 {
		h = append(h, diagHinweis{"gruen", "Keine Auffälligkeiten: Speicher, Last, Temperatur und Zugriffe sind im üblichen Rahmen."})
	}
	return h
}

// GET /api/v1/admin/diagnose
func (s *Server) adminDiagnose(c *gin.Context) {
	p := s.diagMessen()
	diagMu.Lock()
	proben := append([]diagProbe(nil), diagProben...)
	laeufe := append([]diagLauf(nil), diagLaeufe...)
	diagMu.Unlock()
	z := diagZugriffeLesenFuer(diagZugriffLog, time.Now(), diagAnfrager(c), 1500*time.Millisecond)
	platte := datentraeger(s.cfg.DataDir)
	uJetzt, uWar, gedrosselt, uBekannt := diagUnterspannung()
	logs, logZahl := DiagnoseLog()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	c.JSON(http.StatusOK, gin.H{
		"zeit":            time.Now().Unix(),
		"revision":        NodeRevision,
		"laeuft_seit":     processStart.Unix(),
		"kerne":           runtime.NumCPU(),
		"jetzt":           p,
		"heap_mb":         ms.HeapAlloc >> 20,
		"proben":          proben,
		"laeufe":          laeufe,
		"platte":          platte,
		"strom":           gin.H{"bekannt": uBekannt, "unterspannung": uJetzt, "unterspannung_war": uWar, "gedrosselt": gedrosselt},
		"go_marke_mb":     diagGoGrenzeMB,
		"heap":            diagHeapTop(12),
		"zugriffe":        z,
		"hinweise":        wacheHinweise(diagBewerten(p, proben, laeufe, z, platte, uJetzt, uWar, gedrosselt, logZahl)),
		"node_log":        logs,
		"node_log_anzahl": logZahl,
		"nginx_fehler":    diagEnde(diagFehlerLog, 25),
	})
}
