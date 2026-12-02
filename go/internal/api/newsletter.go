package api

// Newsletter (R952).
//
// Rechtlich (DSGVO Art. 6/7, § 7 UWG): Werbung per E-Mail nur mit
// ausdrücklicher, nachweisbarer Einwilligung. Darum:
//   - eigener Haken, nie vorausgewählt, getrennt von den Benachrichtigungen;
//   - gilt erst, wenn die Adresse per Code bestätigt ist (Double-Opt-in);
//   - Zeitpunkt und Wortlaut der Einwilligung werden gespeichert;
//   - jede Ausgabe trägt einen Abmeldelink (ohne Anmeldung) und die Kopfzeilen
//     List-Unsubscribe / List-Unsubscribe-Post (Abmelden mit einem Klick im
//     Mailprogramm, RFC 8058 – verlangen Gmail und Yahoo bei Massenversand).
// Adressen bleiben auf diesem Node; jeder Node verschickt nur an seine Nutzer.

import (
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const newsletterEinwilligung = "Ich möchte den Newsletter des Betreibers dieses Fundus-Nodes per E-Mail erhalten " +
	"(Neuigkeiten zu Fundus und Angeboten). Die Einwilligung kann ich jederzeit über den Link in jeder Ausgabe " +
	"oder in den E-Mail-Einstellungen widerrufen."

func newsletterEinwilligen(sub *mailSub) {
	sub.Newsletter, sub.NewsletterWunsch = true, false
	sub.NewsletterAt = time.Now().Unix()
	sub.NewsletterText = newsletterEinwilligung
	if sub.AbmeldeToken == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		sub.AbmeldeToken = hex.EncodeToString(b)
	}
}

func newsletterAus(sub *mailSub) {
	sub.Newsletter, sub.NewsletterWunsch, sub.NewsletterAt, sub.NewsletterText = false, false, 0, ""
}

// POST /api/v1/mail/newsletter {an: bool} – eigener Haken in den E-Mail-Einstellungen.
func (s *Server) newsletterWahl(c *gin.Context) {
	ms := s.mailer()
	fid := s.sessionFID(c)
	if ms == nil || fid == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Bitte zuerst anmelden."})
		return
	}
	var req struct {
		An bool `json:"an"`
	}
	_ = c.ShouldBindJSON(&req)
	ms.mu.Lock()
	defer ms.mu.Unlock()
	sub, ok := ms.subs[fid]
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Keine Adresse hinterlegt."})
		return
	}
	switch {
	case !req.An:
		newsletterAus(&sub)
	case sub.Confirmed:
		if !sub.Newsletter {
			newsletterEinwilligen(&sub)
		}
	default:
		sub.NewsletterWunsch = true
	}
	ms.subs[fid] = sub
	ms.saveSubsLocked()
	c.JSON(http.StatusOK, gin.H{"ok": true, "newsletter": sub.Newsletter || sub.NewsletterWunsch})
}

// abmeldenPerToken: true, wenn ein Abo zu diesem Token bestand.
func (ms *mailService) abmeldenPerToken(t string) bool {
	if len(t) != 32 {
		return false
	}
	ms.mu.Lock()
	defer ms.mu.Unlock()
	for fid, sub := range ms.subs {
		if sub.AbmeldeToken == t {
			if sub.Newsletter || sub.NewsletterWunsch {
				newsletterAus(&sub)
				ms.subs[fid] = sub
				ms.saveSubsLocked()
			}
			return true
		}
	}
	return false
}

func newsletterSeite(c *gin.Context, status int, inhalt string) {
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.String(status, `<!doctype html><html lang="de"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">`+
		`<title>Newsletter abbestellen</title><style>body{font-family:system-ui,sans-serif;max-width:480px;margin:60px auto;padding:0 16px;color:#222}`+
		`button{font-size:16px;padding:10px 18px;border-radius:8px;border:0;background:#1f6feb;color:#fff;cursor:pointer}</style></head><body>`+
		`<h2>Fundus-Newsletter</h2>`+inhalt+`</body></html>`)
}

// GET /api/v1/mail/abmelden?t=… – Bestätigungsseite. Abgemeldet wird erst per
// POST: Virenscanner und Vorschauen rufen Links in Mails oft selbst auf.
func (s *Server) newsletterAbmeldenSeite(c *gin.Context) {
	t := c.Query("t")
	if len(t) != 32 {
		newsletterSeite(c, http.StatusBadRequest, "<p>Der Link ist unvollständig.</p>")
		return
	}
	newsletterSeite(c, http.StatusOK, `<p>Möchtest du den Newsletter dieses Fundus-Nodes abbestellen?</p>`+
		`<form method="post" action="/api/v1/mail/abmelden?t=`+html.EscapeString(url.QueryEscape(t))+`"><button type="submit">Ja, abbestellen</button></form>`)
}

// POST /api/v1/mail/abmelden?t=… – Formular oder One-Click aus dem Mailprogramm.
func (s *Server) newsletterAbmelden(c *gin.Context) {
	ms := s.mailer()
	if ms == nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	if !extRateAllow("nlab:"+clientIP(c), 20) {
		c.Status(http.StatusTooManyRequests)
		return
	}
	ok := ms.abmeldenPerToken(c.Query("t"))
	if s.nlNetzAbmelden(c.Query("t")) { // R953: verteiltes Adressbuch
		ok = true
	}
	if strings.Contains(c.GetHeader("Content-Type"), "multipart/form-data") || c.PostForm("List-Unsubscribe") == "One-Click" {
		c.Status(http.StatusOK) // One-Click: Mailprogramm erwartet nur 200
		return
	}
	if !ok {
		newsletterSeite(c, http.StatusNotFound, "<p>Diese Abmeldung ist nicht (mehr) gültig – vielleicht wurde die Adresse schon entfernt.</p>")
		return
	}
	newsletterSeite(c, http.StatusOK, "<p>✓ Abbestellt. Du bekommst keinen Newsletter mehr. Benachrichtigungen zu Nachrichten und Käufen bleiben wie eingestellt.</p>")
}

type newsletterEmpfaenger struct {
	FID, Adresse, Token string
	Seit                int64
	Netz                bool // R953: aus dem verteilten Adressbuch (beim Herausgeber bestätigt)
}

// newsletterAlle: Abonnenten dieses Nodes und – beim Herausgeber – die
// bestätigten Adressen aus dem verteilten Adressbuch, jede Adresse einmal.
func (s *Server) newsletterAlle() []newsletterEmpfaenger {
	ms := s.mailer()
	if ms == nil {
		return nil
	}
	l := ms.newsletterListe()
	gesehen := map[string]bool{}
	for _, e := range l {
		gesehen[strings.ToLower(e.Adresse)] = true
	}
	for _, e := range s.nlNetzEmpfaenger() {
		if !gesehen[strings.ToLower(e.Adresse)] {
			gesehen[strings.ToLower(e.Adresse)] = true
			l = append(l, e)
		}
	}
	sort.Slice(l, func(i, j int) bool { return l[i].Seit < l[j].Seit })
	return l
}

func (ms *mailService) newsletterListe() []newsletterEmpfaenger {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	var l []newsletterEmpfaenger
	for fid, sub := range ms.subs {
		if sub.Confirmed && sub.Newsletter && sub.AbmeldeToken != "" {
			l = append(l, newsletterEmpfaenger{FID: fid, Adresse: sub.Address, Token: sub.AbmeldeToken, Seit: sub.NewsletterAt})
		}
	}
	sort.Slice(l, func(i, j int) bool { return l[i].Seit < l[j].Seit })
	return l
}

type newsletterStand struct {
	Laeuft   bool   `json:"laeuft"`
	Betreff  string `json:"betreff,omitempty"`
	Gesamt   int    `json:"gesamt"`
	Gesendet int    `json:"gesendet"`
	Fehler   int    `json:"fehler"`
	Letzter  string `json:"letzter_fehler,omitempty"`
	Ende     int64  `json:"ende,omitempty"`
}

var (
	newsletterMu   sync.Mutex
	newsletterLauf newsletterStand
)

func newsletterStandLesen() newsletterStand {
	newsletterMu.Lock()
	defer newsletterMu.Unlock()
	return newsletterLauf
}

// GET /api/v1/admin/mail/newsletter
func (s *Server) newsletterUebersicht(c *gin.Context) {
	ms := s.mailer()
	if ms == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "nicht verfügbar"})
		return
	}
	l := s.newsletterAlle()
	ms.mu.Lock()
	bestaetigt := 0
	for _, sub := range ms.subs {
		if sub.Confirmed {
			bestaetigt++
		}
	}
	basis := ms.cfg.BaseURL
	ms.mu.Unlock()
	liste := make([]gin.H, 0, len(l))
	for _, e := range l {
		liste = append(liste, gin.H{"adresse": e.Adresse, "seit": e.Seit, "netz": e.Netz})
	}
	c.JSON(http.StatusOK, gin.H{"abonnenten": len(l), "adressen": bestaetigt, "liste": liste,
		"stand": newsletterStandLesen(), "base_url": basis, "einwilligung": newsletterEinwilligung, "netz": s.nlNetzStand()})
}

// GET /api/v1/admin/mail/newsletter.csv – Nachweis der Einwilligungen.
func (s *Server) newsletterCSV(c *gin.Context) {
	ms := s.mailer()
	if ms == nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="newsletter-`+time.Now().Format("2006-01-02")+`.csv"`)
	w := csv.NewWriter(c.Writer)
	w.Comma = ';'
	_ = w.Write([]string{"adresse", "fundus_id", "einwilligung_utc", "bestaetigt_per", "wortlaut"})
	ms.mu.Lock()
	texte := map[string]string{}
	for fid, sub := range ms.subs {
		texte[fid] = sub.NewsletterText
	}
	ms.mu.Unlock()
	for _, e := range s.newsletterAlle() {
		art, text := "Code an die Adresse (Double-Opt-in)", texte[e.FID]
		if e.Netz {
			art, text = "Link in der Bestätigungsmail (Double-Opt-in), Zustimmung beim Anmelden vom Konto unterschrieben", nlZustimmung
		}
		_ = w.Write([]string{e.Adresse, e.FID, time.Unix(e.Seit, 0).UTC().Format(time.RFC3339), art, text})
	}
	w.Flush()
}

// POST /api/v1/admin/mail/newsletter/senden {betreff, text, test, an}
// test=true: nur an „an“ (oder den Absender). Sonst an alle Abonnenten, im
// Hintergrund, eine Mail alle 3 s (Postfach-Anbieter drosseln sonst).
func (s *Server) newsletterSenden(c *gin.Context) {
	ms := s.mailer()
	if ms == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "nicht verfügbar"})
		return
	}
	var req struct {
		Betreff string `json:"betreff"`
		Text    string `json:"text"`
		Test    bool   `json:"test"`
		An      string `json:"an"`
	}
	if c.ShouldBindJSON(&req) != nil || strings.TrimSpace(req.Betreff) == "" || strings.TrimSpace(req.Text) == "" ||
		len(req.Betreff) > 200 || len(req.Text) > 50000 || strings.ContainsAny(req.Betreff, "\r\n") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Betreff und Text werden benötigt (Betreff einzeilig)."})
		return
	}
	ms.mu.Lock()
	basis := strings.TrimRight(ms.cfg.BaseURL, "/")
	von := ms.cfg.From
	an := ms.cfg.Enabled
	ms.mu.Unlock()
	if !an {
		c.JSON(http.StatusConflict, gin.H{"error": "E-Mail-Versand ist nicht eingerichtet."})
		return
	}
	if basis == "" {
		c.JSON(http.StatusConflict, gin.H{"error": "Öffentliche Adresse des Nodes fehlt – ohne sie gibt es keinen Abmeldelink."})
		return
	}
	mail := func(e newsletterEmpfaenger) error {
		link := basis + "/api/v1/mail/abmelden?t=" + url.QueryEscape(e.Token)
		body := strings.TrimSpace(req.Text) + "\n\n—\nDu bekommst diesen Newsletter, weil du ihn auf " + basis +
			" bestellt hast.\nAbbestellen: " + link + "\n"
		kopf := "List-Unsubscribe: <" + link + ">\r\nList-Unsubscribe-Post: List-Unsubscribe=One-Click\r\n"
		return ms.sendMit(e.Adresse, req.Betreff, body, kopf)
	}
	if req.Test {
		ziel := strings.TrimSpace(req.An)
		if !validEmail(ziel) {
			ziel = von
		}
		if err := mail(newsletterEmpfaenger{Adresse: ziel, Token: strings.Repeat("0", 32)}); err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true, "test": ziel})
		return
	}
	liste := s.newsletterAlle()
	if len(liste) == 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "Noch niemand hat den Newsletter bestellt."})
		return
	}
	newsletterMu.Lock()
	if newsletterLauf.Laeuft {
		newsletterMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"error": "Ein Versand läuft noch."})
		return
	}
	newsletterLauf = newsletterStand{Laeuft: true, Betreff: req.Betreff, Gesamt: len(liste)}
	newsletterMu.Unlock()
	go func() {
		for i, e := range liste {
			// Wer sich inzwischen abgemeldet hat, bekommt nichts mehr.
			gueltig := false
			if e.Netz {
				gueltig = s.nlNetzGueltig(e)
			} else {
				ms.mu.Lock()
				sub, ok := ms.subs[e.FID]
				ms.mu.Unlock()
				gueltig = ok && sub.Newsletter && sub.Confirmed && sub.AbmeldeToken == e.Token
			}
			var err error
			if gueltig {
				err = mail(e)
			}
			newsletterMu.Lock()
			if err != nil {
				newsletterLauf.Fehler++
				newsletterLauf.Letzter = fmt.Sprintf("%s: %v", e.Adresse, err)
			} else {
				newsletterLauf.Gesendet++
			}
			newsletterMu.Unlock()
			if i < len(liste)-1 {
				time.Sleep(3 * time.Second)
			}
		}
		newsletterMu.Lock()
		newsletterLauf.Laeuft, newsletterLauf.Ende = false, time.Now().Unix()
		newsletterMu.Unlock()
	}()
	c.JSON(http.StatusOK, gin.H{"ok": true, "gesamt": len(liste)})
}
