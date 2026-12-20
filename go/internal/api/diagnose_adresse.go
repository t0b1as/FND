package api

// R988: Eine Adresse aus dem Zugriffsprotokoll untersuchen.
//
//   GET /api/v1/admin/diagnose/adresse?ip=…   (nur Admin)
//
// Liefert alle Anfragen dieser Adresse aus dem Protokoll, was sie gesucht hat
// (bekannte Angriffsmuster, in Worten erklärt), ob etwas davon Erfolg hatte,
// wem die Adresse laut Rückwärtsauflösung gehört, und ein Urteil. Die
// Übersicht bekommt dieselbe Einordnung je Adresse.

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// diagMuster: woran eine Anfrage als Angriffsversuch zu erkennen ist. Geprüft
// wird der Pfad in Kleinbuchstaben, einmal entschlüsselt (%xx).
type diagMuster struct {
	Name string
	Was  string
	re   *regexp.Regexp
}

var diagMusterListe = []diagMuster{
	{"Code einschleusen (ASP.NET)", "Versuch, über die Adresszeile Programmcode in einen Microsoft-Webserver (ASP.NET) zu schleusen. Fundus ist kein solcher Server.",
		regexp.MustCompile(`/\([a-z]\([^)]*\)\)|end sub|shared sub|\.aspx?|\.ashx|\.asmx|/owa/|/autodiscover|/ecp/`)},
	{"Zugangsdaten-Dateien", "Suche nach versehentlich erreichbaren Dateien mit Passwörtern oder Schlüsseln (.env, .git, .aws, Datenbank-Abzüge).",
		regexp.MustCompile(`/\.env|/\.git|/\.aws|/\.ssh|/\.svn|/\.docker|\.sql($|\?)|\.bak($|\?)|id_rsa|/config\.(ya?ml|php)|/\.htpasswd|/\.npmrc`)},
	{"WordPress", "Suche nach einer WordPress-Installation und ihren bekannten Lücken.",
		regexp.MustCompile(`/wp-|wordpress|xmlrpc\.php|/wlwmanifest`)},
	{"PHP-Anwendungen", "Suche nach PHP-Programmen (phpMyAdmin, PHPUnit, Laravel …). Fundus enthält kein PHP.",
		regexp.MustCompile(`\.php|phpmyadmin|/pma($|/)|/vendor/|/telescope|/_ignition|/laravel`)},
	{"Router und Kameras", "Suche nach Lücken in Routern, Kameras und anderen Netzgeräten.",
		regexp.MustCompile(`/cgi-bin|/boaform|/hnap1|/goform|/setup\.cgi|\.cgi|/gponform|/onvif|/tmui|/remote/login|/dana-na`)},
	{"Java-Dienste", "Suche nach Verwaltungsoberflächen von Java-Diensten (Spring, Tomcat, Jenkins, Solr …).",
		regexp.MustCompile(`/actuator|/manager/html|/jenkins|/solr|/druid|/geoserver|\.jsp|/struts|/jolokia|/nacos`)},
	{"Log4j", "Versuch, die Log4j-Lücke auszulösen (Nachladen von Code über einen fremden Server).",
		regexp.MustCompile(`\$\{jndi:|\$\{(lower|upper|env):`)},
	{"Verzeichnis-Ausbruch", "Versuch, über ../ Dateien außerhalb der Webseite zu lesen (z. B. /etc/passwd).",
		regexp.MustCompile(`\.\./|\.\.\\|etc/passwd|etc/shadow|win\.ini|/proc/self`)},
	{"Befehle einschleusen", "Versuch, Systembefehle unterzuschieben (wget, curl, sh …).",
		regexp.MustCompile(`;\s*(wget|curl|sh|bash|nc)\b|\|\s*(sh|bash)\b|\$\(|` + "`" + `|/bin/(sh|bash)|/shell|cmd=|exec=|system\(`)},
	{"Datenbank-Abfrage einschleusen", "Versuch, über einen Parameter eine Datenbank-Abfrage zu verändern (SQL-Injection).",
		regexp.MustCompile(`union[\s+/*]+(all[\s+/*]+)?select|'\s*or\s*'?1'?\s*=\s*'?1|sleep\(\d|information_schema|waitfor\s+delay`)},
	{"Skript einschleusen", "Versuch, fremdes JavaScript in eine Seite zu bringen (XSS).",
		regexp.MustCompile(`<script|javascript:|onerror\s*=|onload\s*=`)},
}

// Programme, die kein Browser sind.
var reDiagWerkzeug = regexp.MustCompile(`(?i)^(curl|wget|python|go-http-client|libwww-perl|java|okhttp|aiohttp|httpx|axios|node-fetch|ruby|php|zgrab|masscan|nmap|nikto|sqlmap|nuclei|httpie|postmanruntime|scrapy|l9|censys|-)|zgrab|masscan|nuclei|nikto|sqlmap|expanse|censys|internet-measurement|scan`)

// Suchmaschinen: Kennung im Programm-Namen → Endungen, auf die der Name der
// Adresse (Rückwärtsauflösung) enden muss.
var diagSuchmaschinen = []struct {
	Name     string
	re       *regexp.Regexp
	Endungen []string
}{
	{"Google", regexp.MustCompile(`(?i)googlebot|google-inspectiontool|googleother|adsbot-google|storebot-google`), []string{".googlebot.com", ".google.com", ".googleusercontent.com"}},
	{"Bing", regexp.MustCompile(`(?i)bingbot|msnbot|bingpreview`), []string{".search.msn.com"}},
	{"DuckDuckGo", regexp.MustCompile(`(?i)duckduckbot|duckassistbot`), []string{".duckduckgo.com"}},
	{"Yandex", regexp.MustCompile(`(?i)yandex(bot|images)`), []string{".yandex.ru", ".yandex.net", ".yandex.com"}},
	{"Apple", regexp.MustCompile(`(?i)applebot`), []string{".applebot.apple.com"}},
	{"Baidu", regexp.MustCompile(`(?i)baiduspider`), []string{".baidu.com", ".baidu.jp"}},
	{"Qwant", regexp.MustCompile(`(?i)qwant`), []string{".qwant.com"}},
}

var reDiagAndererBot = regexp.MustCompile(`(?i)bot\b|bot/|crawler|spider|slurp|facebookexternalhit|meta-externalagent|gptbot|claudebot|ccbot|bytespider|amazonbot|semrush|ahrefs|mj12|dotbot|petalbot`)

// diagPfadKlar: Pfad zum Prüfen und Anzeigen – einmal entschlüsselt.
func diagPfadKlar(p string) string {
	if u, err := url.PathUnescape(p); err == nil {
		p = u
	}
	return p
}

// diagMusterFinden liefert die Stellen der Muster, die auf den Pfad passen.
func diagMusterFinden(pfad string) []int {
	klein := strings.ToLower(diagPfadKlar(pfad))
	var out []int
	for i := range diagMusterListe {
		if diagMusterListe[i].re.MatchString(klein) {
			out = append(out, i)
		}
	}
	return out
}

// diagMusterErfolg: Wurde ein Angriffsversuch mit Erfolg beantwortet? Nur wenn
// das Muster im PFAD steht. Steht es bloß in den Parametern einer
// gewöhnlichen Seite (/?x=../../etc/passwd), liefert der Node die Seite aus
// und beachtet den Parameter nicht – das ist kein Erfolg.
func diagMusterErfolg(pfad string, status int) bool {
	if status < 200 || status >= 300 {
		return false
	}
	if i := strings.IndexByte(pfad, '?'); i >= 0 {
		pfad = pfad[:i]
	}
	return len(diagMusterFinden(pfad)) > 0
}

// --- Rückwärtsauflösung, mit Gedächtnis --------------------------------------

type diagNameEintrag struct {
	Name       string
	Bestaetigt bool // Name zeigt wieder auf dieselbe Adresse
	Bis        time.Time
}

var (
	diagNamenMu sync.Mutex
	diagNamen   = map[string]diagNameEintrag{}
	// diagNameSuchen ist austauschbar (Tests).
	diagNameSuchen = func(ctx context.Context, ip string) (string, bool) {
		var r net.Resolver
		namen, err := r.LookupAddr(ctx, ip)
		if err != nil || len(namen) == 0 {
			return "", false
		}
		name := strings.TrimSuffix(namen[0], ".")
		adr, err := r.LookupHost(ctx, name)
		if err != nil {
			return name, false
		}
		for _, a := range adr {
			if a == ip {
				return name, true
			}
		}
		return name, false
	}
)

func diagNameBekannt(ip string) (diagNameEintrag, bool) {
	diagNamenMu.Lock()
	defer diagNamenMu.Unlock()
	e, ok := diagNamen[ip]
	if ok && time.Now().After(e.Bis) {
		delete(diagNamen, ip)
		return diagNameEintrag{}, false
	}
	return e, ok
}

// diagNameHolen fragt nach (höchstens `dauer`), merkt sich das Ergebnis 12 h.
func diagNameHolen(ip string, dauer time.Duration) diagNameEintrag {
	if e, ok := diagNameBekannt(ip); ok {
		return e
	}
	if diagPrivat(ip) {
		return diagNameEintrag{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), dauer)
	defer cancel()
	name, best := diagNameSuchen(ctx, ip)
	e := diagNameEintrag{Name: name, Bestaetigt: best, Bis: time.Now().Add(12 * time.Hour)}
	if ctx.Err() != nil && name == "" {
		e.Bis = time.Now().Add(2 * time.Minute) // Zeitüberschreitung: bald neu versuchen
	}
	diagNamenMu.Lock()
	if len(diagNamen) > 2000 {
		diagNamen = map[string]diagNameEintrag{}
	}
	diagNamen[ip] = e
	diagNamenMu.Unlock()
	return e
}

func diagPrivat(ip string) bool {
	a := net.ParseIP(ip)
	return a == nil || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast()
}

// --- Einordnung --------------------------------------------------------------

// diagBild: was über eine Adresse bekannt ist – Grundlage des Urteils.
type diagBild struct {
	IP             string
	Agent          string
	Anfragen       int
	Verdacht       int // Anfragen mit Angriffsmuster
	VerdachtOK     int // … davon mit Erfolg beantwortet (2xx)
	AnmeldungFehl  int // abgewiesene Anmeldeversuche
	AdminFehl      int // abgewiesene Zugriffe auf den Verwaltungsbereich
	Gedrosselt     int
	Selbst         bool // die Adresse, von der gerade gefragt wird
	Name           string
	NameBestaetigt bool
	NameGefragt    bool
}

// diagEinordnen: Stufe (rot/gelb/gruen/"") und ein Satz dazu.
func diagEinordnen(b diagBild) (string, string) {
	werkzeug := reDiagWerkzeug.MatchString(b.Agent) || strings.TrimSpace(b.Agent) == ""
	switch {
	case b.VerdachtOK > 0:
		return "rot", "Angriffsversuch, " + strconv.Itoa(b.VerdachtOK) + " Anfrage(n) wurden mit Erfolg beantwortet – bitte ansehen"
	case b.AnmeldungFehl >= 5:
		return "rot", "Passwort-Raten: " + strconv.Itoa(b.AnmeldungFehl) + " abgewiesene Anmeldeversuche"
	case b.Selbst:
		return "gruen", "du selbst (von dieser Adresse kommt deine Anfrage)"
	case b.Verdacht > 0:
		return "gelb", "Schwachstellensuche – alles abgewiesen"
	case b.AdminFehl >= 3:
		return "gelb", "versucht den Verwaltungsbereich – abgewiesen"
	case diagPrivat(b.IP):
		return "gruen", "eigenes Netz"
	}
	for _, sm := range diagSuchmaschinen {
		if !sm.re.MatchString(b.Agent) {
			continue
		}
		if b.Name != "" {
			for _, e := range sm.Endungen {
				if strings.HasSuffix(strings.ToLower(b.Name), e) && b.NameBestaetigt {
					return "gruen", "Suchmaschine " + sm.Name + " (bestätigt)"
				}
			}
			return "gelb", "gibt sich als " + sm.Name + " aus, kommt aber von " + b.Name
		}
		if b.NameGefragt {
			return "gelb", "gibt sich als " + sm.Name + " aus, Herkunft nicht bestätigt"
		}
		return "", "Suchmaschine " + sm.Name + " (nicht geprüft)"
	}
	switch {
	case reDiagAndererBot.MatchString(b.Agent):
		return "", "automatischer Abruf (Crawler)"
	case werkzeug && b.Gedrosselt > 0:
		return "gelb", "Werkzeug statt Browser, wurde gedrosselt"
	case werkzeug:
		return "", "Werkzeug statt Browser (" + diagAgentKurz(b.Agent) + ")"
	}
	return "", "Browser"
}

func diagAgentKurz(a string) string {
	a = strings.TrimSpace(a)
	if a == "" || a == "-" {
		return "ohne Angabe"
	}
	if i := strings.IndexAny(a, " ("); i > 0 {
		a = a[:i]
	}
	return truncate(a, 30)
}

var (
	reDiagAnmeldung = regexp.MustCompile(`(?i)/(login|anmelden|auth|session|unlock|passwor[dt])`)
	reDiagAdmin     = regexp.MustCompile(`(?i)^/(api/v1/)?admin(/|$)|^/settings`)
)

// diagZaehlen trägt eine Protokollzeile in das Bild ein.
func (b *diagBild) diagZaehlen(methode, pfad string, status int) (muster []int) {
	b.Anfragen++
	muster = diagMusterFinden(pfad)
	if len(muster) > 0 {
		b.Verdacht++
		if diagMusterErfolg(pfad, status) {
			b.VerdachtOK++
		}
	}
	if status == 401 || status == 403 {
		if methode == "POST" && reDiagAnmeldung.MatchString(pfad) {
			b.AnmeldungFehl++
		}
		if reDiagAdmin.MatchString(pfad) {
			b.AdminFehl++
		}
	}
	if status == 429 {
		b.Gedrosselt++
	}
	return muster
}

// --- Einzelne Adresse ----------------------------------------------------------

type diagAnfrage struct {
	T       int64  `json:"t"`
	Methode string `json:"methode"`
	Pfad    string `json:"pfad"`
	Status  int    `json:"status"`
	Bytes   int    `json:"bytes"`
	Muster  string `json:"muster,omitempty"`
}

type diagMusterZahl struct {
	Name     string `json:"name"`
	Was      string `json:"was"`
	Anzahl   int    `json:"anzahl"`
	Erfolg   int    `json:"erfolg"`
	Beispiel string `json:"beispiel"`
}

type diagAdresse struct {
	IP          string           `json:"ip"`
	Fehler      string           `json:"fehler,omitempty"`
	Stufe       string           `json:"stufe"`
	Urteil      string           `json:"urteil"`
	Name        string           `json:"name"`
	NameOK      bool             `json:"name_bestaetigt"`
	Privat      bool             `json:"privat"`
	Anfragen    int              `json:"anfragen"`
	Erste       int64            `json:"erste"`
	Letzte      int64            `json:"letzte"`
	ProtokollAb int64            `json:"protokoll_ab"` // so weit reicht das Protokoll zurück
	Status      map[string]int   `json:"status"`
	Methoden    map[string]int   `json:"methoden"`
	Programme   []diagPfadZahl   `json:"programme"`
	Muster      []diagMusterZahl `json:"muster"`
	Bytes       int64            `json:"bytes"`
	Zeilen      []diagAnfrage    `json:"zeilen"` // die letzten, neueste zuletzt
	Gekuerzt    bool             `json:"gekuerzt"`
}

const diagAdresseZeilen = 250

func diagAdresseLesen(pfad, ip string, selbst bool) diagAdresse {
	a := diagAdresse{IP: ip, Status: map[string]int{}, Methoden: map[string]int{}, Privat: diagPrivat(ip)}
	f, err := os.Open(pfad)
	if err != nil {
		a.Fehler = "Zugriffsprotokoll nicht lesbar: " + err.Error()
		return a
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > diagLogBytes {
		_, _ = f.Seek(st.Size()-diagLogBytes, io.SeekStart)
	}
	bild := diagBild{IP: ip, Selbst: selbst}
	programme := map[string]int{}
	muster := map[int]*diagMusterZahl{}
	vorsatz := []byte(ip + " ")
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		z := sc.Bytes()
		if a.ProtokollAb == 0 {
			if m := reDiagZeile.FindSubmatch(z); m != nil {
				if t, err := time.Parse("02/Jan/2006:15:04:05 -0700", string(m[2])); err == nil {
					a.ProtokollAb = t.Unix()
				}
			}
		}
		if len(z) < len(vorsatz) || string(z[:len(vorsatz)]) != string(vorsatz) {
			continue
		}
		m := reDiagZeile.FindSubmatch(z)
		if m == nil {
			continue
		}
		t, err := time.Parse("02/Jan/2006:15:04:05 -0700", string(m[2]))
		if err != nil {
			continue
		}
		methode, p, agent := string(m[3]), string(m[4]), string(m[7])
		status, _ := strconv.Atoi(string(m[5]))
		groesse, _ := strconv.Atoi(string(m[6]))
		if a.Erste == 0 {
			a.Erste = t.Unix()
		}
		a.Letzte = t.Unix()
		a.Bytes += int64(groesse)
		a.Status[strconv.Itoa(status)]++
		a.Methoden[methode]++
		programme[truncate(agent, 160)]++
		bild.Agent = agent
		treffer := bild.diagZaehlen(methode, p, status)
		var namen []string
		for _, i := range treffer {
			mz := muster[i]
			if mz == nil {
				mz = &diagMusterZahl{Name: diagMusterListe[i].Name, Was: diagMusterListe[i].Was, Beispiel: truncate(diagPfadKlar(p), 200)}
				muster[i] = mz
			}
			mz.Anzahl++
			if diagMusterErfolg(p, status) {
				mz.Erfolg++
			}
			namen = append(namen, diagMusterListe[i].Name)
		}
		a.Zeilen = append(a.Zeilen, diagAnfrage{T: t.Unix(), Methode: methode, Pfad: truncate(diagPfadKlar(p), 300),
			Status: status, Bytes: groesse, Muster: strings.Join(namen, ", ")})
		if len(a.Zeilen) > 2*diagAdresseZeilen {
			a.Zeilen = append(a.Zeilen[:0], a.Zeilen[len(a.Zeilen)-diagAdresseZeilen:]...)
			a.Gekuerzt = true
		}
	}
	if len(a.Zeilen) > diagAdresseZeilen {
		a.Zeilen = a.Zeilen[len(a.Zeilen)-diagAdresseZeilen:]
		a.Gekuerzt = true
	}
	a.Anfragen = bild.Anfragen
	for p, n := range programme {
		a.Programme = append(a.Programme, diagPfadZahl{Pfad: p, Anzahl: n})
	}
	sort.Slice(a.Programme, func(i, j int) bool { return a.Programme[i].Anzahl > a.Programme[j].Anzahl })
	if len(a.Programme) > 8 {
		a.Programme = a.Programme[:8]
	}
	for _, mz := range muster {
		a.Muster = append(a.Muster, *mz)
	}
	sort.Slice(a.Muster, func(i, j int) bool { return a.Muster[i].Anzahl > a.Muster[j].Anzahl })
	if !a.Privat {
		n := diagNameHolen(ip, 3*time.Second)
		a.Name, a.NameOK = n.Name, n.Bestaetigt
		bild.Name, bild.NameBestaetigt, bild.NameGefragt = n.Name, n.Bestaetigt, true
	}
	// Mehrere Programme von einer Adresse: für das Urteil zählt das häufigste.
	if len(a.Programme) > 0 {
		bild.Agent = a.Programme[0].Pfad
	}
	a.Stufe, a.Urteil = diagEinordnen(bild)
	if a.Anfragen == 0 && a.Fehler == "" {
		a.Urteil = "keine Anfragen dieser Adresse im Protokoll"
	}
	return a
}

// diagAnfrager: von welcher Adresse die laufende Anfrage kommt (hinter nginx).
func diagAnfrager(c *gin.Context) string {
	for _, k := range []string{"X-Real-IP", "X-Forwarded-For"} {
		if v := strings.TrimSpace(strings.Split(c.GetHeader(k), ",")[0]); v != "" && net.ParseIP(v) != nil {
			return v
		}
	}
	return c.ClientIP()
}

// GET /api/v1/admin/diagnose/adresse?ip=…
func (s *Server) adminDiagnoseAdresse(c *gin.Context) {
	ip := strings.TrimSpace(c.Query("ip"))
	if net.ParseIP(ip) == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "keine gültige Adresse"})
		return
	}
	c.JSON(http.StatusOK, diagAdresseLesen(diagZugriffLog, ip, ip == diagAnfrager(c)))
}

// diagIPsEinordnen ergänzt die Übersicht um Einordnung und Namen. Namen, die
// noch nicht bekannt sind, werden gemeinsam erfragt – höchstens `dauer` lang.
func diagIPsEinordnen(ips []diagIP, bilder map[string]*diagBild, selbst string, dauer time.Duration) {
	var wg sync.WaitGroup
	for i := range ips {
		if _, ok := diagNameBekannt(ips[i].IP); ok || diagPrivat(ips[i].IP) {
			continue
		}
		wg.Add(1)
		go func(ip string) {
			defer wg.Done()
			diagNameHolen(ip, dauer)
		}(ips[i].IP)
	}
	wg.Wait()
	for i := range ips {
		b := bilder[ips[i].IP]
		if b == nil {
			continue
		}
		b.Agent = ips[i].Agent
		b.Selbst = selbst != "" && ips[i].IP == selbst
		if n, ok := diagNameBekannt(ips[i].IP); ok {
			b.Name, b.NameBestaetigt, b.NameGefragt = n.Name, n.Bestaetigt, true
			ips[i].Name = n.Name
		}
		ips[i].Stufe, ips[i].Urteil = diagEinordnen(*b)
	}
}
