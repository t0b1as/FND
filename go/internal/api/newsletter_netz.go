package api

// Verteiltes Newsletter-Adressbuch (R953).
//
// Wer beim Anmelden zustimmt, dessen Adresse wird auf ALLE Nodes verteilt –
// aber versiegelt: lesen kann sie nur der Herausgeber des Newsletters. Sonst
// bekäme jeder, der irgendwo einen Node betreibt, sämtliche Adressen in die
// Hand (Spam), und ein Widerruf ließe sich nie durchsetzen.
//
//   - Eintrag je Konto (Record "nlabo:<FundusID>", Topic fundus.newsletter):
//     Siegel = X25519 (Einmalschlüssel) + XChaCha20-Poly1305 an den
//     öffentlichen Schlüssel des Herausgebers; unterschrieben vom Konto.
//     Neuere Fassung gewinnt; Widerruf = Fassung ohne Siegel.
//   - Herausgeber ist der Node mit dem privaten Schlüssel
//     (DataDir/newsletter-herausgeber.key). Der öffentliche Schlüssel steckt
//     im signierten Release (newsletter_herausgeber.pub).
//   - Double-Opt-in beim Herausgeber: Er entsiegelt neue Einträge und schickt
//     eine Bestätigungsmail; erst nach dem Klick zählt die Adresse. Die beim
//     Anmelden eingetippte Adresse ist ja nicht geprüft.
//   - Solange ein Node den Herausgeber-Schlüssel nicht kennt, wartet die
//     Zustimmung lokal und wird bei der nächsten Anmeldung versiegelt.

import (
	"bytes"
	"crypto/mlkem"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fundus/node/internal/identity"
	"github.com/fundus/node/internal/storage"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/curve25519"
)

//go:embed newsletter_herausgeber.pub
var nlHerausgeberEingebaut string

const (
	nlTopic    = "fundus.newsletter"
	nlTextVers = "v1"
	// nlZustimmung: Wortlaut, dem beim Anmelden zugestimmt wird.
	nlZustimmung = "Ich bin einverstanden, dass meine E-Mail-Adresse in das verteilte Fundus-Adressbuch aufgenommen wird " +
		"(verschlüsselt auf den Fundus-Nodes gespeichert, lesbar nur für den Herausgeber des Newsletters) und ich den " +
		"Fundus-Newsletter zu neuen Funktionen und Änderungen per E-Mail erhalte. Die Adresse wird per Bestätigungsmail geprüft. " +
		"Widerruf jederzeit: über den Link in jeder Ausgabe oder im Menü unter „E-Mail-Benachrichtigungen“."
)

var nlMu sync.Mutex // Schlüssel-, Warte- und Listendatei

func nlPubAus(hexText string) []byte {
	// Erstes Feld: X25519 (32 Byte hex). Ein zweites Feld trägt seit R958 den
	// ML-KEM-Teil (newsletter_pq.go).
	f := strings.Fields(hexText)
	if len(f) == 0 {
		return nil
	}
	b, err := hex.DecodeString(f[0])
	if err != nil || len(b) != 32 {
		return nil
	}
	return b
}

func (s *Server) nlSchluesselPfad() string {
	return filepath.Join(s.cfg.DataDir, "newsletter-herausgeber.key")
}

// nlEigenerSchluessel: privater Schlüssel, wenn dieser Node Herausgeber ist.
func (s *Server) nlEigenerSchluessel() []byte {
	if s.cfg == nil || s.cfg.DataDir == "" {
		return nil
	}
	b, err := os.ReadFile(s.nlSchluesselPfad())
	if err != nil {
		return nil
	}
	return nlPubAus(string(b)) // gleiche Form: 32 Byte hex
}

// nlHerausgeberPub: an wen wird versiegelt? Eingebaut (Release), sonst der eigene.
func (s *Server) nlHerausgeberPub() []byte {
	if p := nlPubAus(nlHerausgeberEingebaut); p != nil {
		return p
	}
	if priv := s.nlEigenerSchluessel(); priv != nil {
		if p, err := curve25519.X25519(priv, curve25519.Basepoint); err == nil {
			return p
		}
	}
	return nil
}

func nlSchluessel(geheim, einmal, pub []byte) []byte {
	h := sha256.New()
	h.Write([]byte("fundus-newsletter-v1"))
	h.Write(geheim)
	h.Write(einmal)
	h.Write(pub)
	return h.Sum(nil)
}

// nlSiegeln: nur der Inhaber des privaten Schlüssels zu pub kann öffnen.
// Mit kem (R958) hybrid: X25519 UND ML-KEM-768 – wer die Einträge heute
// mitschneidet, kann sie auch dann nicht öffnen, wenn die Kurve später fällt.
func nlSiegeln(pub []byte, kem *mlkem.EncapsulationKey768, klar []byte) (string, error) {
	var e [32]byte
	if _, err := rand.Read(e[:]); err != nil {
		return "", err
	}
	einmal, err := curve25519.X25519(e[:], curve25519.Basepoint)
	if err != nil {
		return "", err
	}
	geheim, err := curve25519.X25519(e[:], pub)
	if err != nil {
		return "", err
	}
	vorsatz, kopf, schluessel := "", append([]byte{}, einmal...), nlSchluessel(geheim, einmal, pub)
	if kem != nil {
		geheimKEM, ct := kem.Encapsulate()
		vorsatz, kopf = nlSiegelV2, append(kopf, ct...)
		schluessel = nlSchluesselV2(geheim, geheimKEM, einmal, ct, pub)
	}
	aead, err := chacha20poly1305.NewX(schluessel)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	var ad []byte // v1: ohne Zusatzdaten (wie seit R953); v2: Kopf gebunden
	if kem != nil {
		ad = append([]byte{}, kopf...)
	}
	aus := append(append([]byte{}, kopf...), nonce...)
	return vorsatz + base64.StdEncoding.EncodeToString(aead.Seal(aus, nonce, klar, ad)), nil
}

func nlOeffnen(priv []byte, kemDK *mlkem.DecapsulationKey768, siegel string) ([]byte, error) {
	v2 := strings.HasPrefix(siegel, nlSiegelV2)
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(siegel, nlSiegelV2))
	kopfLen := 32
	if v2 {
		kopfLen += mlkem.CiphertextSize768
	}
	if err != nil || len(b) < kopfLen+24+16 {
		return nil, errors.New("Siegel unlesbar")
	}
	pub, err := curve25519.X25519(priv, curve25519.Basepoint)
	if err != nil {
		return nil, err
	}
	geheim, err := curve25519.X25519(priv, b[:32])
	if err != nil {
		return nil, err
	}
	schluessel := nlSchluessel(geheim, b[:32], pub)
	var ad []byte
	if v2 {
		if kemDK == nil {
			return nil, errors.New("Siegel braucht den ML-KEM-Schlüssel des Herausgebers")
		}
		geheimKEM, err := kemDK.Decapsulate(b[32:kopfLen])
		if err != nil {
			return nil, err
		}
		schluessel, ad = nlSchluesselV2(geheim, geheimKEM, b[:32], b[32:kopfLen], pub), b[:kopfLen]
	}
	aead, err := chacha20poly1305.NewX(schluessel)
	if err != nil {
		return nil, err
	}
	return aead.Open(nil, b[kopfLen:kopfLen+24], b[kopfLen+24:], ad)
}

type nlInhalt struct {
	Email string `json:"email"`
	Zeit  int64  `json:"zeit"`
	Text  string `json:"text"` // Fassung des Wortlauts
}

func nlSignaturText(fid, stand, aktiv, siegel string) []byte {
	return []byte("fundus-newsletter|" + fid + "|" + stand + "|" + aktiv + "|" + siegel)
}

// nlVeroeffentlichen: Eintrag des Kontos schreiben und verteilen.
// email leer = Widerruf.
func (s *Server) nlVeroeffentlichen(c *gin.Context, id *identity.Identity, email string, pub []byte, kem *mlkem.EncapsulationKey768) error {
	if s.store == nil {
		return errors.New("Speicher nicht verfügbar")
	}
	fid := strings.ToLower(id.FundusID)
	jetzt := time.Now()
	stand, aktiv, siegel := strconv.FormatInt(jetzt.Unix(), 10), "0", ""
	if email != "" {
		klar, _ := json.Marshal(nlInhalt{Email: email, Zeit: jetzt.Unix(), Text: nlTextVers})
		var err error
		if siegel, err = nlSiegeln(pub, kem, klar); err != nil {
			return err
		}
		aktiv = "1"
	}
	sig, err := id.Sign(nlSignaturText(fid, stand, aktiv, siegel))
	if err != nil {
		return err
	}
	rec := &storage.Record{ID: "nlabo:" + fid, Type: storage.RecordNewsletterAbo, OwnerID: fid, CreatedAt: jetzt, UpdatedAt: jetzt,
		Data: map[string]any{"fundus_id": fid, "pub_key": id.PublicKeyHex, "stand": stand, "aktiv": aktiv, "siegel": siegel, "sig": sig}}
	if err := s.store.Put(rec); err != nil {
		return err
	}
	if s.node != nil {
		if raw, e := json.Marshal(rec); e == nil {
			_ = s.node.Publish(c.Request.Context(), nlTopic, raw)
		}
	}
	return nil
}

// ── wartende Zustimmungen (Herausgeber-Schlüssel noch unbekannt) ─────────────

func (s *Server) nlWartendPfad() string {
	return filepath.Join(s.cfg.DataDir, "newsletter-wartend.json")
}

func (s *Server) nlWartendLesen() map[string]string { // unter nlMu
	m := map[string]string{}
	if b, err := os.ReadFile(s.nlWartendPfad()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func (s *Server) nlWartendSetzen(fid, email string) {
	nlMu.Lock()
	defer nlMu.Unlock()
	m := s.nlWartendLesen()
	if email == "" {
		if _, ok := m[fid]; !ok {
			return
		}
		delete(m, fid)
	} else {
		m[fid] = email
	}
	if len(m) == 0 {
		_ = os.Remove(s.nlWartendPfad())
		return
	}
	_ = jsonAtomar(s.nlWartendPfad(), m, 0o600)
}

func (s *Server) nlEntscheidMerken(fid, e string) {
	kontenMu.Lock()
	defer kontenMu.Unlock()
	k := s.kontenLaden()
	if k[fid] == nil {
		k[fid] = &kontoEintrag{Erste: time.Now().Unix()}
	}
	k[fid].NLEntscheid, k[fid].NLZeit = e, time.Now().Unix()
	s.kontenSchreiben()
}

// ── Nutzer ───────────────────────────────────────────────────────────────────

func (s *Server) registerNewsletterNetz() {
	if s.cfg == nil || s.cfg.DataDir == "" {
		return
	}
	g := s.router.Group("/api/v1/newsletter")
	g.GET("/status", s.nlStatus)
	g.POST("/zustimmen", s.nlZustimmen)
	g.POST("/ablehnen", s.nlAblehnen)
	s.router.GET("/api/v1/mail/bestaetigen", s.nlBestaetigenSeite)
	s.router.POST("/api/v1/mail/bestaetigen", s.nlBestaetigen)
	a := s.router.Group("/api/v1/admin/mail/newsletter")
	a.Use(s.adminAuthMiddleware())
	a.POST("/herausgeber", s.nlHerausgeberWerden)
	go s.nlHerausgeberSchleife()
}

// GET /api/v1/newsletter/status → {angemeldet, entschieden, aktiv, text}
func (s *Server) nlStatus(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil || sess.identity == nil {
		c.JSON(http.StatusOK, gin.H{"angemeldet": false})
		return
	}
	fid := strings.ToLower(sess.identity.FundusID)
	// Wartende Zustimmung nachreichen, sobald der Schlüssel bekannt ist.
	nlMu.Lock()
	wartet := s.nlWartendLesen()[fid]
	nlMu.Unlock()
	if pub := s.nlHerausgeberPub(); wartet != "" && pub != nil {
		if s.nlVeroeffentlichen(c, sess.identity, wartet, pub, s.nlKEMPub()) == nil {
			s.nlWartendSetzen(fid, "")
			wartet = ""
		}
	}
	aktiv, imNetz := wartet != "", false
	if s.store != nil {
		if rec, err := s.store.Get(storage.RecordNewsletterAbo, "nlabo:"+fid); err == nil && rec != nil && rec.Data != nil {
			imNetz = true
			if a, _ := rec.Data["aktiv"].(string); a == "1" {
				aktiv = true
			}
		}
	}
	kontenMu.Lock()
	e := s.kontenLaden()[fid]
	entschieden := e != nil && e.NLEntscheid != ""
	kontenMu.Unlock()
	c.JSON(http.StatusOK, gin.H{"angemeldet": true, "entschieden": entschieden || imNetz || aktiv, "aktiv": aktiv, "text": nlZustimmung})
}

// POST /api/v1/newsletter/zustimmen {email}
func (s *Server) nlZustimmen(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil || sess.identity == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Bitte zuerst anmelden."})
		return
	}
	var req struct {
		Email string `json:"email"`
	}
	_ = c.ShouldBindJSON(&req)
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if !validEmail(email) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Bitte eine gültige E-Mail-Adresse angeben."})
		return
	}
	if !isLANRequest(c) && !extRateAllow("nlzu:"+clientIP(c), 6) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Zu viele Anfragen."})
		return
	}
	fid := strings.ToLower(sess.identity.FundusID)
	wartet := false
	if pub := s.nlHerausgeberPub(); pub != nil {
		if err := s.nlVeroeffentlichen(c, sess.identity, email, pub, s.nlKEMPub()); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		s.nlWartendSetzen(fid, "")
	} else {
		s.nlWartendSetzen(fid, email)
		wartet = true
	}
	s.nlEntscheidMerken(fid, "ja")
	c.JSON(http.StatusOK, gin.H{"ok": true, "wartet": wartet})
}

// POST /api/v1/newsletter/ablehnen – „nein“ beim Anmelden oder späterer Widerruf.
func (s *Server) nlAblehnen(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil || sess.identity == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Bitte zuerst anmelden."})
		return
	}
	fid := strings.ToLower(sess.identity.FundusID)
	s.nlWartendSetzen(fid, "")
	if s.store != nil {
		if rec, err := s.store.Get(storage.RecordNewsletterAbo, "nlabo:"+fid); err == nil && rec != nil && rec.Data != nil {
			if a, _ := rec.Data["aktiv"].(string); a == "1" {
				if err := s.nlVeroeffentlichen(c, sess.identity, "", nil, nil); err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
			}
		}
	}
	s.nlEntscheidMerken(fid, "nein")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// ── Herausgeber ──────────────────────────────────────────────────────────────

type nlNetzEintrag struct {
	Email        string `json:"email"`
	Stand        int64  `json:"stand"` // Fassung des Eintrags im Netz
	Zeit         int64  `json:"zeit"`  // Zustimmung laut Siegel
	Aktiv        bool   `json:"aktiv"`
	Bestaetigt   bool   `json:"bestaetigt,omitempty"`
	BestaetigtAt int64  `json:"bestaetigt_at,omitempty"`
	AnfrageAt    int64  `json:"anfrage_at,omitempty"` // Bestätigungsmail verschickt
	Abgemeldet   bool   `json:"abgemeldet,omitempty"` // per Link – gilt bis zu einer NEUEN Zustimmung
	Token        string `json:"token"`
}

func (s *Server) nlNetzPfad() string { return filepath.Join(s.cfg.DataDir, "newsletter-netz.json") }

func (s *Server) nlNetzLesen() map[string]*nlNetzEintrag { // unter nlMu
	m := map[string]*nlNetzEintrag{}
	if s.cfg == nil || s.cfg.DataDir == "" {
		return m
	}
	if b, err := os.ReadFile(s.nlNetzPfad()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func (s *Server) nlNetzSchreiben(m map[string]*nlNetzEintrag) {
	_ = jsonAtomar(s.nlNetzPfad(), m, 0o600)
}

func nlToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// nlNetzAbgleichen: Einträge aus dem Netz entsiegeln und in die eigene Liste
// übernehmen. Liefert, wem noch eine Bestätigungsmail fehlt.
func (s *Server) nlNetzAbgleichen() (offen []string) {
	priv := s.nlEigenerSchluessel()
	if priv == nil || s.store == nil {
		return nil
	}
	kemDK := s.nlEigenerKEM() // R958: für hybrid versiegelte Einträge
	recs, err := s.store.List(storage.RecordNewsletterAbo)
	if err != nil {
		return nil
	}
	nlMu.Lock()
	defer nlMu.Unlock()
	m := s.nlNetzLesen()
	geaendert := false
	for _, r := range recs {
		if r == nil || r.Data == nil || r.DeletedAt != nil {
			continue
		}
		txt := func(k string) string { v, _ := r.Data[k].(string); return v }
		fid, standT, aktiv, siegel := strings.ToLower(txt("fundus_id")), txt("stand"), txt("aktiv"), txt("siegel")
		stand, _ := strconv.ParseInt(standT, 10, 64)
		if fid == "" || stand <= 0 || stand > time.Now().Unix()+600 || r.ID != "nlabo:"+fid {
			continue
		}
		e := m[fid]
		if e != nil && stand <= e.Stand {
			continue
		}
		if !identity.Verify(nlSignaturText(fid, standT, aktiv, siegel), txt("sig"), fid, txt("pub_key")) {
			continue // nicht vom Konto unterschrieben
		}
		if e == nil {
			e = &nlNetzEintrag{Token: nlToken()}
			m[fid] = e
		}
		geaendert = true
		standAlt := e.Stand
		e.Stand = stand
		if aktiv != "1" {
			e.Aktiv = false
			continue
		}
		klar, err := nlOeffnen(priv, kemDK, siegel)
		var in nlInhalt
		if err != nil || json.Unmarshal(klar, &in) != nil || !validEmail(in.Email) {
			// An einen anderen Schlüssel versiegelt, beschädigt – oder hybrid
			// versiegelt, und der ML-KEM-Teil fehlt hier noch (R958). Stand
			// nicht fortschreiben: Mit vollständigem Schlüssel klappt es später.
			e.Aktiv, e.Stand = false, standAlt
			continue
		}
		neu := strings.ToLower(in.Email)
		if neu != e.Email || e.Abgemeldet || !e.Aktiv {
			// neue Adresse oder neue Zustimmung nach Abmeldung: erneut bestätigen
			e.Bestaetigt, e.BestaetigtAt, e.AnfrageAt, e.Abgemeldet = false, 0, 0, false
			e.Token = nlToken()
		}
		e.Email, e.Zeit, e.Aktiv = neu, in.Zeit, true
	}
	// R955: je ADRESSE höchstens eine Bestätigungsmail in 7 Tagen – sonst
	// könnte jemand mit vielen Konten eine fremde Adresse mit Mails zuschütten.
	// Ist die Adresse schon über ein anderes Konto bestätigt, braucht es keine.
	belegt := map[string]bool{}
	for _, e := range m {
		if e.Aktiv && !e.Abgemeldet && (e.Bestaetigt || time.Now().Unix()-e.AnfrageAt < 7*86400) {
			belegt[e.Email] = true
		}
	}
	for fid, e := range m {
		if e.Aktiv && !e.Bestaetigt && !e.Abgemeldet && e.AnfrageAt == 0 && !belegt[e.Email] {
			belegt[e.Email] = true
			offen = append(offen, fid)
		}
	}
	if geaendert {
		s.nlNetzSchreiben(m)
	}
	return offen
}

// nlHerausgeberSchleife: regelmäßig abgleichen und Bestätigungsmails schicken
// (höchstens 20 je Durchgang, eine alle 3 s).
func (s *Server) nlHerausgeberSchleife() {
	time.Sleep(90 * time.Second)
	for {
		s.nlBestaetigungenSenden()
		time.Sleep(10 * time.Minute)
	}
}

func (s *Server) nlBestaetigungenSenden() {
	defer func() { _ = recover() }()
	offen := s.nlNetzAbgleichen()
	ms := s.mailer()
	if len(offen) == 0 || ms == nil {
		return
	}
	ms.mu.Lock()
	basis, an := strings.TrimRight(ms.cfg.BaseURL, "/"), ms.cfg.Enabled
	ms.mu.Unlock()
	if !an || basis == "" {
		return
	}
	if len(offen) > 20 {
		offen = offen[:20]
	}
	for _, fid := range offen {
		nlMu.Lock()
		e := s.nlNetzLesen()[fid]
		nlMu.Unlock()
		if e == nil || !e.Aktiv || e.Bestaetigt || e.AnfrageAt != 0 {
			continue
		}
		link := basis + "/api/v1/mail/bestaetigen?t=" + url.QueryEscape(e.Token)
		err := ms.send(e.Email, "Fundus-Newsletter: bitte bestätigen",
			"Für diese Adresse wurde beim Anmelden bei Fundus der Newsletter zu neuen Funktionen und Änderungen bestellt.\n\n"+
				"Bitte bestätige das mit diesem Link:\n"+link+"\n\n"+
				"Ohne Bestätigung bekommst du nichts weiter – falls du das nicht warst, ignoriere diese Nachricht einfach.")
		if err != nil {
			if s.log != nil {
				s.log.Debug("Newsletter-Bestätigung nicht zugestellt", zap.Error(err))
			}
			return // Mailserver gestört: beim nächsten Durchgang erneut
		}
		nlMu.Lock()
		m := s.nlNetzLesen()
		if m[fid] != nil {
			m[fid].AnfrageAt = time.Now().Unix()
			s.nlNetzSchreiben(m)
		}
		nlMu.Unlock()
		time.Sleep(3 * time.Second)
	}
}

// GET /api/v1/mail/bestaetigen?t=… – Seite mit Knopf (Scanner rufen Links selbst auf).
func (s *Server) nlBestaetigenSeite(c *gin.Context) {
	t := c.Query("t")
	if len(t) != 32 {
		newsletterSeite(c, http.StatusBadRequest, "<p>Der Link ist unvollständig.</p>")
		return
	}
	newsletterSeite(c, http.StatusOK, `<p>Möchtest du den Fundus-Newsletter zu neuen Funktionen und Änderungen an diese Adresse erhalten?</p>`+
		`<form method="post" action="/api/v1/mail/bestaetigen?t=`+url.QueryEscape(t)+`"><button type="submit">Ja, bestätigen</button></form>`)
}

// POST /api/v1/mail/bestaetigen?t=…
func (s *Server) nlBestaetigen(c *gin.Context) {
	if !extRateAllow("nlbe:"+clientIP(c), 20) {
		c.Status(http.StatusTooManyRequests)
		return
	}
	t := c.Query("t")
	ok := false
	if len(t) == 32 {
		nlMu.Lock()
		m := s.nlNetzLesen()
		for _, e := range m {
			if e.Token == t && e.Aktiv && !e.Abgemeldet {
				if !e.Bestaetigt {
					e.Bestaetigt, e.BestaetigtAt = true, time.Now().Unix()
					s.nlNetzSchreiben(m)
				}
				ok = true
				break
			}
		}
		nlMu.Unlock()
	}
	if !ok {
		newsletterSeite(c, http.StatusNotFound, "<p>Dieser Link ist nicht (mehr) gültig.</p>")
		return
	}
	newsletterSeite(c, http.StatusOK, "<p>✓ Bestätigt. Du bekommst künftig den Fundus-Newsletter. Abbestellen geht über den Link in jeder Ausgabe.</p>")
}

// nlNetzAbmelden: Abmeldung per Link aus dem Newsletter.
func (s *Server) nlNetzAbmelden(t string) bool {
	if len(t) != 32 || s.cfg == nil || s.cfg.DataDir == "" {
		return false
	}
	nlMu.Lock()
	defer nlMu.Unlock()
	m := s.nlNetzLesen()
	for _, e := range m {
		if e.Token == t {
			if !e.Abgemeldet {
				e.Abgemeldet, e.Bestaetigt = true, false
				s.nlNetzSchreiben(m)
			}
			return true
		}
	}
	return false
}

// nlNetzEmpfaenger: bestätigte Adressen aus dem verteilten Adressbuch.
func (s *Server) nlNetzEmpfaenger() []newsletterEmpfaenger {
	if s.nlEigenerSchluessel() == nil {
		return nil
	}
	nlMu.Lock()
	defer nlMu.Unlock()
	var l []newsletterEmpfaenger
	for fid, e := range s.nlNetzLesen() {
		if e.Aktiv && e.Bestaetigt && !e.Abgemeldet {
			l = append(l, newsletterEmpfaenger{FID: fid, Adresse: e.Email, Token: e.Token, Seit: e.BestaetigtAt, Netz: true})
		}
	}
	return l
}

func (s *Server) nlNetzGueltig(e newsletterEmpfaenger) bool {
	nlMu.Lock()
	defer nlMu.Unlock()
	x := s.nlNetzLesen()[e.FID]
	return x != nil && x.Aktiv && x.Bestaetigt && !x.Abgemeldet && x.Token == e.Token
}

// nlNetzStand: Zahlen für die Übersicht.
func (s *Server) nlNetzStand() gin.H {
	aus := gin.H{"herausgeber": s.nlEigenerSchluessel() != nil, "eingebaut": strings.TrimSpace(nlHerausgeberEingebaut) != "",
		"pq_eingebaut": nlKEMPubAus(nlHerausgeberEingebaut) != nil}
	if p := s.nlHerausgeberPub(); p != nil {
		aus["pub"] = hex.EncodeToString(p)
	}
	if priv := s.nlEigenerSchluessel(); priv != nil {
		eigen, _ := curve25519.X25519(priv, curve25519.Basepoint)
		aus["eigener_pub"] = hex.EncodeToString(eigen)
		ein := nlPubAus(nlHerausgeberEingebaut)
		aus["passt"] = ein == nil || hex.EncodeToString(ein) == hex.EncodeToString(eigen)
		// R958: ML-KEM-Teil – hat ihn dieser Node, und versiegeln die Nodes damit?
		dk, einKEM := s.nlEigenerKEM(), nlKEMPubAus(nlHerausgeberEingebaut)
		aus["pq"] = dk != nil
		aus["pq_passt"] = dk != nil && (einKEM == nil || bytes.Equal(einKEM.Bytes(), dk.EncapsulationKey().Bytes()))
		nlMu.Lock()
		best, wart := 0, 0
		for _, e := range s.nlNetzLesen() {
			if e.Aktiv && !e.Abgemeldet {
				if e.Bestaetigt {
					best++
				} else {
					wart++
				}
			}
		}
		nlMu.Unlock()
		aus["bestaetigt"], aus["unbestaetigt"] = best, wart
	}
	if s.store != nil {
		if recs, err := s.store.List(storage.RecordNewsletterAbo); err == nil {
			n := 0
			for _, r := range recs {
				if r != nil && r.Data != nil && r.DeletedAt == nil {
					if a, _ := r.Data["aktiv"].(string); a == "1" {
						n++
					}
				}
			}
			aus["eintraege"] = n // versiegelte Einträge auf diesem Node
		}
	}
	return aus
}

// POST /api/v1/admin/mail/newsletter/herausgeber – diesen Node zum Herausgeber
// machen (Schlüsselpaar erzeugen). Nur aus dem Heimnetz.
func (s *Server) nlHerausgeberWerden(c *gin.Context) {
	if !isLANRequest(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Nur aus dem Heimnetz."})
		return
	}
	// R954: vorhandenen Schlüssel einspielen (statt einen neuen zu erzeugen).
	// R958: „<X25519 hex> <ML-KEM-Seed hex>“ – der zweite Teil macht das Siegel
	// quantensicher; er lässt sich zu einem vorhandenen Schlüssel nachreichen.
	var req struct {
		Schluessel string `json:"schluessel"`
	}
	_ = c.ShouldBindJSON(&req)
	felder := strings.Fields(req.Schluessel)
	var vorgabe, vorgabeKEM []byte
	if len(felder) > 0 {
		vorgabe = nlPubAus(felder[0])
		if vorgabe == nil || len(felder) > 2 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Der Schlüssel muss aus 64 Hex-Zeichen bestehen (dahinter wahlweise der ML-KEM-Teil)."})
			return
		}
		if len(felder) == 2 {
			if vorgabeKEM = nlKEMSeedAus(felder[1]); vorgabeKEM == nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "Der ML-KEM-Teil muss aus 128 Hex-Zeichen bestehen."})
				return
			}
		}
	}
	nlMu.Lock()
	priv, kem := s.nlEigenerSchluessel(), s.nlEigenerKEMSeed()
	if priv != nil && vorgabe != nil && !bytes.Equal(priv, vorgabe) {
		nlMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"error": "Auf diesem Node liegt bereits ein anderer Herausgeber-Schlüssel."})
		return
	}
	if kem != nil && vorgabeKEM != nil && !bytes.Equal(kem, vorgabeKEM) {
		nlMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"error": "Auf diesem Node liegt bereits ein anderer ML-KEM-Schlüssel."})
		return
	}
	neu := false
	if priv == nil {
		neu = true
		priv = vorgabe
		if priv == nil { // ganz neu: beide Teile erzeugen
			priv, vorgabeKEM = make([]byte, 32), make([]byte, mlkem.SeedSize)
			_, e1 := rand.Read(priv)
			_, e2 := rand.Read(vorgabeKEM)
			if e1 != nil || e2 != nil {
				nlMu.Unlock()
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Zufallszahlen nicht verfügbar"})
				return
			}
		}
	}
	if kem == nil && vorgabeKEM != nil {
		kem, neu = vorgabeKEM, true
	}
	if neu {
		zeile := hex.EncodeToString(priv)
		if kem != nil {
			zeile += " " + hex.EncodeToString(kem)
		}
		if err := os.WriteFile(s.nlSchluesselPfad(), []byte(zeile+"\n"), 0o600); err != nil {
			nlMu.Unlock()
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}
	nlMu.Unlock()
	pub, _ := curve25519.X25519(priv, curve25519.Basepoint)
	aus := gin.H{"ok": true, "pub": hex.EncodeToString(pub), "pq": kem != nil}
	if dk := s.nlEigenerKEM(); dk != nil {
		aus["pub_kem"] = hex.EncodeToString(dk.EncapsulationKey().Bytes())
	}
	go s.nlBestaetigungenSenden()
	c.JSON(http.StatusOK, aus)
}
