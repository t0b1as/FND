package api

// Shop-Import (R959): Produkte eines Webshops werden Marktplatz-Angebote.
//
// Quellen:
//   - ein Squarespace-Shop (Adresse der Shop-Seite, z.B. https://www.
//     polymerschmie.de/shop) – EINMALIGER Import, gedacht zum Umzug: Produkte,
//     Varianten, Bilder und Texte werden übernommen, danach sind es normale
//     Fundus-Angebote. Ein erneuter Import ergänzt nur und löscht nie.
//   - ein Produkt-Feed (/feed.json, polymerschmiede-shop) – optional auch
//     laufend als Spiegel („Automatisch abgleichen“).
//
// Der Node liest die Quelle und hält dazu passende
// Angebote vor – angelegt unter dem Fundus-Konto des Betreibers, damit Käufer
// mit FND (Escrow) oder PayPal direkt an ihn zahlen können:
//
//   - Je Produkt EIN Angebot; Varianten werden dessen Ausführungen mit eigenem
//     Preis (R961). Bis R960 gab es je Variante ein Angebot – diese werden
//     zusammengeführt (shop_zusammen.go).
//   - Bilder werden einmal geladen und in den FileStore gelegt; unveränderte
//     Bilder werden nicht erneut geladen.
//   - Geänderte Texte/Preise/Bilder werden übernommen, verschwundene Produkte
//     gelöscht (signierter Tombstone wie beim normalen Löschen).
//   - Bestand: Die Zahl aus dem Shop wird nur geschrieben, wenn sie sich im
//     Shop ändert. Verkäufe in Fundus ziehen den Bestand wie gewohnt ab, ohne
//     dass der nächste Abgleich sie wieder überschreibt.
//
// NEUE Angebote brauchen die Unterschrift des Kontos (creator_sig). Die gibt
// es nur, solange das Konto auf diesem Node angemeldet ist. Ist es das nicht,
// bleiben neue Produkte „wartend“, bis es sich wieder anmeldet; Änderungen an
// bestehenden Angeboten unterschreibt wie beim Bearbeiten der Node.
//
// Gespeichert in <DataDir>/shop-spiegel.json.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"lukechampine.com/blake3"

	"github.com/fundus/node/internal/geo"
	"github.com/fundus/node/internal/grid"
	"github.com/fundus/node/internal/identity"
	"github.com/fundus/node/internal/p2p"
	"github.com/fundus/node/internal/shopspiegel"
	"github.com/fundus/node/internal/storage"
)

type shopSpiegelConfig struct {
	Aktiv        bool    `json:"aktiv"`
	FeedURL      string  `json:"feed_url"`
	Konto        string  `json:"konto"` // Fundus-ID, unter der die Angebote erscheinen
	PLZ          string  `json:"plz"`
	Zuordnung    string  `json:"zuordnung"`     // "Shop-Kategorie = Fundus-Kategorie" je Zeile
	IntervallMin int     `json:"intervall_min"` // Abstand der automatischen Abgleiche
	Wallet       string  `json:"wallet"`        // FND-Empfangsadresse (optional)
	PayPal       string  `json:"paypal"`        // leer = Empfänger des Kontos (R923)
	Canonical    bool    `json:"canonical"`     // Google: Shop-Seite ist das Original
	Unbegrenzt   int     `json:"unbegrenzt"`    // Stückzahl bei unbegrenztem Shop-Bestand
	Digital      bool    `json:"digital"`       // digitale Produkte übernehmen
	Abholung     bool    `json:"abholung"`      // auch Selbstabholung anbieten (sonst nur Versand)
	Versand      float64 `json:"versand"`       // Versandkosten, wenn die Quelle keine nennt (Squarespace)
}

type shopSpiegelEintrag struct {
	ListingID     string            `json:"listing_id"`
	Titel         string            `json:"titel"`
	Fingerabdruck string            `json:"fp"`
	Bestand       int               `json:"bestand"` // zuletzt vom Shop übernommen (-1 = unbegrenzt)
	Bilder        map[string]string `json:"bilder"`  // Bild-URL → Content-Hash
	Vorschau      map[string]string `json:"vorschau"`
}

type shopSpiegelLauf struct {
	Start         int64    `json:"start"`
	Ende          int64    `json:"ende"`
	Laeuft        bool     `json:"laeuft"`
	Fehler        string   `json:"fehler,omitempty"`
	Neu           int      `json:"neu"`
	Geaendert     int      `json:"geaendert"`
	Unveraendert  int      `json:"unveraendert"`
	Geloescht     int      `json:"geloescht"`
	Zusammen      int      `json:"zusammen,omitempty"` // R961: Produkte, deren Varianten-Angebote vereint wurden
	Wartend       int      `json:"wartend"`
	Uebersprungen int      `json:"uebersprungen"`
	Hinweise      []string `json:"hinweise,omitempty"`
}

type shopSpiegelDatei struct {
	Config    shopSpiegelConfig              `json:"config"`
	Eintraege map[string]*shopSpiegelEintrag `json:"eintraege"`
	Lauf      shopSpiegelLauf                `json:"lauf"`
}

var (
	shopSpiegelMu      sync.Mutex
	shopSpiegelLaeuft  atomic.Bool
	shopSpiegelOnce    sync.Once
	shopSpiegelAnstoss = make(chan struct{}, 1)
	shopSpiegelPLZ     = regexp.MustCompile(`^\d{5}$`)
	shopSpiegelWallet  = regexp.MustCompile(`^0x[0-9a-fA-F]{40}$`)
)

func (s *Server) shopSpiegelPfad() string { return filepath.Join(s.cfg.DataDir, "shop-spiegel.json") }

func (s *Server) shopSpiegelLesen() *shopSpiegelDatei {
	d := &shopSpiegelDatei{Eintraege: map[string]*shopSpiegelEintrag{}}
	d.Config.IntervallMin = 60
	d.Config.Unbegrenzt = 10
	d.Config.Versand = 4.90
	d.Config.Zuordnung = shopspiegel.StandardZuordnung
	if b, err := os.ReadFile(s.shopSpiegelPfad()); err == nil {
		_ = json.Unmarshal(b, d)
	}
	if d.Eintraege == nil {
		d.Eintraege = map[string]*shopSpiegelEintrag{}
	}
	if d.Config.IntervallMin < 15 {
		d.Config.IntervallMin = 15
	}
	if d.Config.Unbegrenzt < 1 {
		d.Config.Unbegrenzt = 10
	}
	return d
}

func (s *Server) shopSpiegelSchreiben(d *shopSpiegelDatei) error {
	b, err := json.MarshalIndent(d, "", " ")
	if err != nil {
		return err
	}
	tmp := s.shopSpiegelPfad() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.shopSpiegelPfad())
}

// ── Endpunkte (Admin-Gruppe: Heimnetz bzw. Eigentümer-Sitzung) ─────────────

// GET /api/v1/admin/shopspiegel
func (s *Server) shopSpiegelZeigen(c *gin.Context) {
	shopSpiegelMu.Lock()
	d := s.shopSpiegelLesen()
	shopSpiegelMu.Unlock()
	liste := []gin.H{}
	for k, e := range d.Eintraege {
		liste = append(liste, gin.H{"schluessel": k, "listing_id": e.ListingID, "titel": e.Titel})
	}
	d.Lauf.Laeuft = shopSpiegelLaeuft.Load()
	c.JSON(http.StatusOK, gin.H{
		"config": d.Config, "lauf": d.Lauf, "angebote": liste,
		"angemeldet":         s.sessionFID(c),
		"konto_angemeldet":   s.shopSpiegelIdentitaet(d.Config.Konto) != nil,
		"standard_zuordnung": shopspiegel.StandardZuordnung,
		"kategorien":         shopspiegel.StandardKategorien,
	})
}

// POST /api/v1/admin/shopspiegel – Einstellungen speichern. Das Konto ist
// immer das angemeldete: Wer den Spiegel einrichtet, verkauft auch.
func (s *Server) shopSpiegelSpeichern(c *gin.Context) {
	fid := s.sessionFID(c)
	if fid == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Bitte mit dem Fundus-Konto anmelden, unter dem die Shop-Produkte erscheinen sollen."})
		return
	}
	var req shopSpiegelConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	req.FeedURL = strings.TrimSpace(req.FeedURL)
	if req.FeedURL != "" {
		u, err := url.Parse(req.FeedURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Adresse wie https://www.example.de/shop (Squarespace) oder https://shop.example.de/feed.json"})
			return
		}
	} else if req.Aktiv {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Ohne Feed-Adresse lässt sich der Spiegel nicht einschalten."})
		return
	}
	req.PLZ = strings.TrimSpace(req.PLZ)
	if req.PLZ != "" && !shopSpiegelPLZ.MatchString(req.PLZ) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "PLZ: fünf Ziffern"})
		return
	}
	req.Wallet = strings.TrimSpace(req.Wallet)
	if req.Wallet != "" && !shopSpiegelWallet.MatchString(req.Wallet) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "FND-Adresse: 0x und 40 Hex-Zeichen"})
		return
	}
	req.PayPal = strings.TrimSpace(req.PayPal)
	if req.PayPal != "" {
		n, err := paypalEmpfaengerNorm(req.PayPal)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		req.PayPal = n
	}
	if _, fehler := shopspiegel.Zuordnung(req.Zuordnung); len(fehler) > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": strings.Join(fehler, " · ")})
		return
	}
	if req.IntervallMin < 15 {
		req.IntervallMin = 15
	}
	if req.Versand < 0 || req.Versand > 500 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Versandkosten 0 bis 500 €"})
		return
	}
	if req.IntervallMin > 24*60 {
		req.IntervallMin = 24 * 60
	}
	if req.Unbegrenzt < 1 || req.Unbegrenzt > 999 {
		req.Unbegrenzt = 10
	}
	shopSpiegelMu.Lock()
	d := s.shopSpiegelLesen()
	if d.Config.Konto != "" && !strings.EqualFold(d.Config.Konto, fid) && len(d.Eintraege) > 0 {
		shopSpiegelMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"error": "Der Spiegel gehört einem anderen Konto. Erst dort „Alle Shop-Angebote entfernen“."})
		return
	}
	req.Konto = fid
	d.Config = req
	err := s.shopSpiegelSchreiben(d)
	shopSpiegelMu.Unlock()
	if err != nil {
		s.internalError(c, err)
		return
	}
	// R965: geänderte Einstellung "Shop-Seite als Original" gleich an den
	// vorhandenen Angeboten nachziehen (geht ohne erreichbaren Shop).
	s.safeGo("shop-original", func() { s.shopNurZusammenfuehren() })
	c.JSON(http.StatusOK, gin.H{"ok": true, "config": d.Config})
}

// POST /api/v1/admin/shopspiegel/abgleich – sofort abgleichen.
func (s *Server) shopSpiegelJetzt(c *gin.Context) {
	if s.sessionFID(c) == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Bitte anmelden."})
		return
	}
	if shopSpiegelLaeuft.Load() {
		c.JSON(http.StatusOK, gin.H{"ok": true, "laeuft": true})
		return
	}
	select {
	case shopSpiegelAnstoss <- struct{}{}:
	default:
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// POST /api/v1/admin/shopspiegel/entfernen – alle gespiegelten Angebote
// löschen und den Spiegel ausschalten.
func (s *Server) shopSpiegelEntfernen(c *gin.Context) {
	if s.sessionFID(c) == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Bitte anmelden."})
		return
	}
	if !shopSpiegelLaeuft.CompareAndSwap(false, true) {
		c.JSON(http.StatusConflict, gin.H{"error": "Gerade läuft ein Abgleich – bitte gleich noch einmal."})
		return
	}
	defer shopSpiegelLaeuft.Store(false)
	shopSpiegelMu.Lock()
	d := s.shopSpiegelLesen()
	shopSpiegelMu.Unlock()
	n := 0
	for _, e := range d.Eintraege {
		if rec, err := s.store.Get(storage.RecordListing, e.ListingID); err == nil && rec != nil && rec.DeletedAt == nil {
			if s.shopSpiegelLoeschen(rec) == nil {
				n++
			}
		}
	}
	shopSpiegelMu.Lock()
	d = s.shopSpiegelLesen()
	d.Eintraege = map[string]*shopSpiegelEintrag{}
	d.Config.Aktiv = false
	_ = s.shopSpiegelSchreiben(d)
	shopSpiegelMu.Unlock()
	c.JSON(http.StatusOK, gin.H{"ok": true, "geloescht": n})
}

// ── Schleife ───────────────────────────────────────────────────────────────

func (s *Server) shopSpiegelSchleife() {
	defer func() {
		if r := recover(); r != nil {
			if s.log != nil {
				s.log.Error("Shop-Spiegel abgebrochen", zap.Any("grund", r))
			}
			shopSpiegelLaeuft.Store(false)
			time.Sleep(time.Minute)
			go s.shopSpiegelSchleife()
		}
	}()
	shopZusammenGeprueft := false
	sofort := false
	select { // nach dem Start erst Luft holen – oder sofort, wenn angestoßen
	case <-shopSpiegelAnstoss:
		sofort = true
	case <-time.After(3 * time.Minute):
	}
	for {
		shopSpiegelMu.Lock()
		d := s.shopSpiegelLesen()
		shopSpiegelMu.Unlock()
		if !shopZusammenGeprueft { // R961: einmal nach dem Start, ohne neu zu importieren
			shopZusammenGeprueft = true
			s.shopNurZusammenfuehren()
		}
		if d.Config.FeedURL != "" {
			faellig := time.Unix(d.Lauf.Ende, 0).Add(time.Duration(d.Config.IntervallMin) * time.Minute)
			if sofort || (d.Config.Aktiv && (d.Lauf.Ende == 0 || time.Now().After(faellig))) ||
				(d.Lauf.Wartend > 0 && s.shopSpiegelIdentitaet(d.Config.Konto) != nil) {
				s.shopSpiegelAbgleich()
			}
		}
		sofort = false
		select {
		case <-shopSpiegelAnstoss:
			sofort = true
		case <-time.After(5 * time.Minute):
		}
	}
}

// shopSpiegelIdentitaet: Identität des Kontos, falls es auf diesem Node
// angemeldet ist (nur dann können NEUE Angebote unterschrieben werden).
func (s *Server) shopSpiegelIdentitaet(fid string) *identity.Identity {
	if fid == "" {
		return nil
	}
	sessionMu.RLock()
	defer sessionMu.RUnlock()
	if sess := sessionStore[fid]; sess != nil && sess.identity != nil {
		return sess.identity
	}
	for k, sess := range sessionStore {
		if strings.EqualFold(k, fid) && sess != nil && sess.identity != nil {
			return sess.identity
		}
	}
	return nil
}

var shopSpiegelClient = &http.Client{
	Timeout: 40 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 4 {
			return errors.New("zu viele Weiterleitungen")
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return errors.New("Weiterleitung auf " + req.URL.Scheme + " nicht erlaubt")
		}
		return nil
	},
}

func shopSpiegelHolen(ctx context.Context, adresse string, max int64) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, adresse, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "FundusShopSpiegel/1.0 (+https://fnd.resolve.bar)")
	resp, err := shopSpiegelClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("%s antwortet mit %s", adresse, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(b)) > max {
		return nil, "", fmt.Errorf("%s ist größer als %d MB", adresse, max>>20)
	}
	return b, strings.ToLower(resp.Header.Get("Content-Type")), nil
}

func (s *Server) shopSpiegelAbgleich() {
	if !shopSpiegelLaeuft.CompareAndSwap(false, true) {
		return
	}
	defer shopSpiegelLaeuft.Store(false)
	lauf := shopSpiegelLauf{Start: time.Now().Unix(), Laeuft: true}
	shopSpiegelMu.Lock()
	d := s.shopSpiegelLesen()
	d.Lauf.Laeuft = true
	_ = s.shopSpiegelSchreiben(d)
	shopSpiegelMu.Unlock()

	cfg := d.Config
	eintraege := d.Eintraege
	fehler := func(msg string) {
		lauf.Fehler = msg
	}
	defer func() {
		lauf.Ende = time.Now().Unix()
		lauf.Laeuft = false
		shopSpiegelMu.Lock()
		akt := s.shopSpiegelLesen()
		akt.Eintraege = eintraege
		akt.Lauf = lauf
		_ = s.shopSpiegelSchreiben(akt)
		shopSpiegelMu.Unlock()
		if s.log != nil {
			s.log.Info("Shop-Spiegel abgeglichen", zap.Int("neu", lauf.Neu), zap.Int("geaendert", lauf.Geaendert),
				zap.Int("geloescht", lauf.Geloescht), zap.Int("wartend", lauf.Wartend), zap.String("fehler", lauf.Fehler))
		}
	}()

	if s.store == nil {
		fehler("Kein Speicher")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	// R961: Angebote je Variante (bis R960) und doppelt angelegte zuerst
	// zusammenführen – unabhängig davon, ob die Quelle noch erreichbar ist.
	if z := s.shopZusammenfuehren(ctx, eintraege); z.Zusammen+z.Entfernt > 0 {
		lauf.Zusammen, lauf.Geloescht = z.Zusammen, z.Entfernt
		lauf.Hinweise = append(lauf.Hinweise, z.Hinweise...)
	}
	feed, sq, err := s.shopQuelleLesen(ctx, cfg.FeedURL, &lauf)
	if err != nil {
		fehler("Quelle nicht lesbar: " + err.Error())
		return
	}
	if len(feed.Shipping) == 0 {
		feed.Shipping = map[string]string{"DE": fmt.Sprintf("%.2f", cfg.Versand)}
	}
	zuordnung, _ := shopspiegel.Zuordnung(cfg.Zuordnung)
	liste, hinweise := shopspiegel.Aufbereiten(feed, shopspiegel.Optionen{Zuordnung: zuordnung})
	lauf.Hinweise = append(lauf.Hinweise, hinweise...)
	if len(liste) == 0 && len(eintraege) > 0 {
		// Schutz: Ein leerer Feed (Shop falsch eingestellt, Datenbank weg)
		// soll nicht alle Angebote löschen.
		fehler("Feed enthält keine Produkte – vorhandene Angebote bleiben unverändert.")
		return
	}
	feedHost := ""
	if u, err := url.Parse(cfg.FeedURL); err == nil {
		feedHost = strings.ToLower(u.Hostname())
	}
	shopHost := ""
	if u, err := url.Parse(feed.URL); err == nil {
		shopHost = strings.ToLower(u.Hostname())
	}
	ident := s.shopSpiegelIdentitaet(cfg.Konto)
	paypal := cfg.PayPal
	if paypal == "" {
		paypal = s.kontoPayPal(cfg.Konto)
	}
	me := s.nodeID()
	// R961: Angebote, die es schon gibt, aber nicht in der Ablage stehen (etwa
	// weil der Node mitten im Import ausfiel), übernehmen statt neu anlegen.
	vorhanden := map[string]*storage.Record{}
	for k, l := range s.shopEigeneAngebote() {
		vorhanden[k] = l[0]
	}
	zwischenspeichern := func() {
		shopSpiegelMu.Lock()
		akt := s.shopSpiegelLesen()
		akt.Eintraege = eintraege
		_ = s.shopSpiegelSchreiben(akt)
		shopSpiegelMu.Unlock()
	}

	imFeed := map[string]bool{}
	for _, e := range liste {
		if e.Digital && !cfg.Digital {
			lauf.Uebersprungen++
			continue
		}
		imFeed[e.Schluessel] = true
		st := eintraege[e.Schluessel]
		var rec *storage.Record
		if st != nil && st.ListingID != "" {
			if r, err := s.store.Get(storage.RecordListing, st.ListingID); err == nil && r != nil && r.DeletedAt == nil {
				if r.OwnerID == me {
					rec = r
				}
			}
		}
		if rec == nil {
			if r := vorhanden[e.Schluessel]; r != nil {
				rec = r
				st = &shopSpiegelEintrag{ListingID: r.ID, Bestand: -2}
			}
		}
		if rec == nil && ident == nil {
			lauf.Wartend++
			continue
		}
		if st == nil {
			st = &shopSpiegelEintrag{Bestand: -2}
		}
		if st.Bilder == nil {
			st.Bilder = map[string]string{}
		}
		if st.Vorschau == nil {
			st.Vorschau = map[string]string{}
		}
		// Bilder: nur neue laden; nur vom Shop selbst (Feed- oder Shop-Host).
		var hashes, vorschau []any
		for _, bu := range e.Bilder {
			h := st.Bilder[bu]
			if h == "" {
				u, err := url.Parse(bu)
				if err != nil {
					continue
				}
				host := strings.ToLower(u.Hostname())
				sqBild := sq && (strings.HasSuffix(host, ".squarespace-cdn.com") || strings.HasSuffix(host, ".squarespace.com"))
				if host != feedHost && host != shopHost && !sqBild {
					lauf.Hinweise = append(lauf.Hinweise, "Bild von fremder Adresse ausgelassen: "+u.Host)
					continue
				}
				h, err = s.shopSpiegelBild(ctx, bu)
				if err != nil {
					lauf.Hinweise = append(lauf.Hinweise, e.Titel+": Bild – "+err.Error())
					continue
				}
				st.Bilder[bu] = h
				st.Vorschau[h] = shopSpiegelVorschau(ctx, s, h)
			}
			hashes = append(hashes, h)
			vorschau = append(vorschau, st.Vorschau[h])
		}
		if sq {
			// Die alte Shop-Seite verschwindet – kein Verweis dorthin.
			e.URL = ""
		}
		fp := e.Fingerabdruck(cfg.PLZ, cfg.Wallet, paypal, fmt.Sprint(cfg.Canonical, cfg.Abholung), fmt.Sprint(hashes...))
		bestandGeaendert := st.Bestand != e.Bestand
		if rec != nil && st.Fingerabdruck == fp && !bestandGeaendert {
			lauf.Unveraendert++
			continue
		}
		daten := map[string]any{
			"title":         e.Titel,
			"description":   sanitizeRichText(e.Beschreibung),
			"category":      e.Kategorie,
			"condition":     "neuwertig",
			"price":         e.Preis,
			"delivery":      "shipping",
			"shipping_cost": e.Versand,
			"pickup":        cfg.Abholung,
			"keywords":      anyStrings(e.Stichworte),
			"images":        vorschau,
			"image_hashes":  hashes,
			"shop_key":      e.Schluessel,
		}
		// R961: Ausführungen (leere Liste entfernt frühere).
		vl := make([]any, 0, len(e.Varianten))
		for _, v := range e.Varianten {
			m := map[string]any{"name": v.Name, "price": v.Preis}
			if !v.Verfuegbar {
				m["aus"] = true
			}
			vl = append(vl, m)
		}
		if len(vl) > 0 || rec != nil {
			daten["variants"] = vl
		}
		if e.URL != "" {
			daten["shop_url"] = e.URL
			daten["shop_name"] = feed.Shop
			daten["shop_canonical"] = cfg.Canonical && strings.HasPrefix(e.URL, "https://")
		}
		if e.Streichpreis > e.Preis {
			daten["compare_price"] = e.Streichpreis
		} else if rec != nil {
			daten["compare_price"] = nil
		}
		if cfg.PLZ != "" {
			daten["plz"] = cfg.PLZ
		}
		if cfg.Wallet != "" {
			daten["seller_wallet"] = cfg.Wallet
		}
		if paypal != "" {
			daten["paypal"] = paypal
		}
		if rec == nil || bestandGeaendert {
			q := e.Bestand
			if q < 0 {
				q = cfg.Unbegrenzt
			}
			daten["quantity"] = float64(q)
			daten["sold"] = q <= 0
		}
		if rec == nil {
			if ident != nil {
				daten["contact_pub_key"] = ident.PublicKeyHex
				daten["contact_fundus_id"] = ident.FundusID
			}
			neu, err := s.shopSpiegelAnlegen(ctx, daten, ident)
			if err != nil {
				lauf.Hinweise = append(lauf.Hinweise, e.Titel+": "+err.Error())
				continue
			}
			st.ListingID = neu.ID
			lauf.Neu++
			if lauf.Neu%5 == 0 { // R961: Stand sichern – ein Ausfall mitten im Import legte sonst alles doppelt an
				st.Titel, st.Fingerabdruck, st.Bestand = e.Titel, fp, e.Bestand
				eintraege[e.Schluessel] = st
				zwischenspeichern()
			}
		} else {
			if err := s.shopSpiegelAendern(ctx, rec, daten); err != nil {
				lauf.Hinweise = append(lauf.Hinweise, e.Titel+": "+err.Error())
				continue
			}
			lauf.Geaendert++
		}
		st.Titel = e.Titel
		st.Fingerabdruck = fp
		st.Bestand = e.Bestand
		eintraege[e.Schluessel] = st
	}
	// Was der Shop nicht mehr führt, verschwindet auch hier – nur beim
	// laufenden Spiegel eines eigenen Feeds. Ein Import löscht nie.
	for k, st := range eintraege {
		if !cfg.Aktiv || sq {
			break
		}
		if imFeed[k] {
			continue
		}
		if rec, err := s.store.Get(storage.RecordListing, st.ListingID); err == nil && rec != nil && rec.DeletedAt == nil && rec.OwnerID == me {
			if err := s.shopSpiegelLoeschen(rec); err != nil {
				lauf.Hinweise = append(lauf.Hinweise, st.Titel+": löschen – "+err.Error())
				continue
			}
		}
		for _, h := range st.Bilder {
			if s.fileStore != nil && len(h) == 64 {
				s.fileStore.RemoveFromIndex(h)
			}
		}
		delete(eintraege, k)
		lauf.Geloescht++
	}
	if lauf.Wartend > 0 {
		lauf.Hinweise = append(lauf.Hinweise, fmt.Sprintf("%d neue Produkte warten: Das Konto muss auf diesem Node angemeldet sein, um sie zu unterschreiben.", lauf.Wartend))
	}
	if len(lauf.Hinweise) > 40 {
		lauf.Hinweise = append(lauf.Hinweise[:40], fmt.Sprintf("… und %d weitere", len(lauf.Hinweise)-40))
	}
}

// shopQuelleLesen: Produkt-Feed (/feed.json) oder Squarespace-Shop.
func (s *Server) shopQuelleLesen(ctx context.Context, adresse string, lauf *shopSpiegelLauf) (*shopspiegel.Feed, bool, error) {
	u, err := url.Parse(adresse)
	if err != nil || u.Host == "" {
		return nil, false, errors.New("ungültige Adresse")
	}
	mitJSON := func(x *url.URL) string {
		y := *x
		q := y.Query()
		q.Set("format", "json")
		y.RawQuery = q.Encode()
		y.Fragment = ""
		return y.String()
	}
	ersteURL := adresse
	if !strings.HasSuffix(strings.ToLower(u.Path), ".json") {
		ersteURL = mitJSON(u)
	}
	roh, _, err := shopSpiegelHolen(ctx, ersteURL, 8<<20)
	if err != nil {
		return nil, false, err
	}
	if !shopspiegel.IstSquarespaceListe(roh) {
		f, err := shopspiegel.Lesen(roh)
		return f, false, err
	}
	// Squarespace: Liste seitenweise, dann jedes Produkt einzeln.
	basis := *u
	basis.RawQuery, basis.Fragment = "", ""
	if !strings.HasSuffix(basis.Path, "/") {
		basis.Path += "/"
	}
	feed := &shopspiegel.Feed{Shop: strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."),
		URL: u.Scheme + "://" + u.Host, Currency: "EUR", Products: []shopspiegel.Produkt{}}
	var pfade []string
	gesehen := map[string]bool{}
	for seite := 0; seite < 40; seite++ {
		pf, naechste, err := shopspiegel.SquarespaceListe(roh)
		if err != nil {
			return nil, true, err
		}
		for _, p := range pf {
			if !gesehen[p] {
				gesehen[p] = true
				pfade = append(pfade, p)
			}
		}
		if naechste == "" {
			break
		}
		n, err := basis.Parse(naechste)
		if err != nil {
			break
		}
		if roh, _, err = shopSpiegelHolen(ctx, mitJSON(n), 8<<20); err != nil {
			lauf.Hinweise = append(lauf.Hinweise, "Weitere Seite der Produktliste nicht abrufbar: "+err.Error())
			break
		}
	}
	for _, pfad := range pfade {
		if ctx.Err() != nil {
			return nil, true, ctx.Err()
		}
		pu, err := basis.Parse(pfad)
		if err != nil {
			continue
		}
		var prod shopspiegel.Produkt
		perr := errors.New("nicht abrufbar")
		if pj, _, err := shopSpiegelHolen(ctx, mitJSON(pu), 4<<20); err == nil {
			prod, perr = shopspiegel.SquarespaceProdukt(pj, basis.String())
		}
		if perr != nil { // Rückfall: normale Produktseite
			if ph, _, err := shopSpiegelHolen(ctx, pu.String(), 4<<20); err == nil {
				prod, perr = shopspiegel.SquarespaceHTML(ph, pu.String())
			}
		}
		if perr != nil {
			lauf.Hinweise = append(lauf.Hinweise, pu.Path+": "+perr.Error())
			continue
		}
		if prod.URL == "" {
			prod.URL = pu.String()
		}
		feed.Products = append(feed.Products, prod)
		select {
		case <-ctx.Done():
		case <-time.After(300 * time.Millisecond): // die Seite nicht bedrängen
		}
	}
	if len(pfade) > 0 && len(feed.Products) == 0 {
		return nil, true, errors.New("keins der Produkte ließ sich lesen")
	}
	return feed, true, nil
}

func anyStrings(in []string) []any {
	out := make([]any, 0, len(in))
	for _, s := range in {
		out = append(out, s)
	}
	return out
}

// shopSpiegelBild lädt ein Produktbild und legt es in den FileStore
// (Redundanz 1 wie die Bilder aus dem Angebotsformular).
func (s *Server) shopSpiegelBild(ctx context.Context, adresse string) (string, error) {
	if s.fileStore == nil {
		return "", errors.New("Dateispeicher nicht verfügbar")
	}
	b, typ, err := shopSpiegelHolen(ctx, adresse, 12<<20)
	if err != nil {
		return "", err
	}
	mime := strings.TrimSpace(strings.SplitN(typ, ";", 2)[0])
	if !strings.HasPrefix(mime, "image/") {
		mime = http.DetectContentType(b)
		if !strings.HasPrefix(mime, "image/") {
			return "", errors.New("kein Bild")
		}
	}
	name := filepath.Base(strings.SplitN(adresse, "?", 2)[0])
	return s.fileStore.UploadWithRedundancy(ctx, bytes.NewReader(b), mime, name, 1)
}

// shopSpiegelVorschau: kleines Vorschaubild als data-URL für den Datensatz
// (wie das Formular: sofortige Anzeige, auch auf anderen Nodes).
func shopSpiegelVorschau(ctx context.Context, s *Server, hash string) string {
	if s.fileStore == nil {
		return ""
	}
	var buf bytes.Buffer
	if err := s.fileStore.Download(ctx, hash, &buf); err != nil {
		return ""
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(buf.Bytes()))
	if err != nil || cfg.Width*cfg.Height > maxDecodePixels {
		return ""
	}
	src, _, err := image.Decode(bytes.NewReader(buf.Bytes()))
	if err != nil {
		return ""
	}
	b := src.Bounds()
	tw, th := thumbDimensions(b.Dx(), b.Dy(), 200)
	dst := applyOrientation(lanczosDownscale(src, tw, th), exifOrientation(buf.Bytes()))
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 70}); err != nil {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(out.Bytes())
}

// shopSpiegelAnlegen: wie createListing, nur ohne Anfrage – Ersteller und
// Unterschrift kommen aus der angemeldeten Identität des Kontos.
func (s *Server) shopSpiegelAnlegen(ctx context.Context, body map[string]any, ident *identity.Identity) (*storage.Record, error) {
	if ident == nil {
		return nil, errors.New("Konto nicht angemeldet")
	}
	if p, ok := body["price"]; ok {
		body["price_min"] = p
		body["price_max"] = p
	}
	if plz, ok := body["plz"].(string); ok && plz != "" {
		lat, lon := grid.PLZCentroid(plz)
		if lat != 0 || lon != 0 {
			body["lat"] = lat
			body["lon"] = lon
			body["geohash"] = geo.GeohashEncode(lat, lon, 6)
		}
	}
	hstr := fmt.Sprintf("%v|%v|%v|%v|%v", body["title"], body["description"], body["category"],
		body["condition"], body["image_hashes"])
	sum := blake3.Sum256([]byte(hstr))
	body["content_hash"] = "0x" + hex.EncodeToString(sum[:])
	fid := strings.ToLower(ident.FundusID)
	body["creator_fid"] = fid
	if sig, err := ident.Sign([]byte("fundus-listing:" + fid + ":" + body["content_hash"].(string))); err == nil {
		body["creator_sig"] = sig
	}
	ownerID := ""
	if s.node != nil {
		ownerID = s.node.ID().String()
	}
	rec := &storage.Record{
		ID:        generateID(),
		Type:      storage.RecordListing,
		OwnerID:   ownerID,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
		Data:      body,
	}
	if s.node != nil {
		if sig, err := s.node.SignData(rec.ZumUnterschreiben()); err == nil {
			rec.Signature = sig
		}
	}
	s.queueThumbs(listingImageHashes(rec.Data))
	if err := s.store.Put(rec); err != nil {
		return nil, err
	}
	if s.node != nil {
		if data, err := marshalRecord(rec); err == nil {
			_ = s.node.Publish(ctx, p2p.TopicListings, data)
		}
	}
	s.indexNowAngebot(rec.ID) // R967
	return rec, nil
}

// shopSpiegelAendern: wie updateListing (gleiche Übernahme-Regeln).
func (s *Server) shopSpiegelAendern(ctx context.Context, rec *storage.Record, body map[string]any) error {
	for k, v := range body {
		if v == nil { // Feld entfernen (z.B. kein Streichpreis mehr)
			delete(body, k)
			if rec.Data != nil {
				delete(rec.Data, k)
			}
		}
	}
	s.applyListingUpdate(rec, body)
	rec.UpdatedAt = time.Now()
	if s.node != nil {
		if sig, err := s.node.SignData(rec.ZumUnterschreiben()); err == nil {
			rec.Signature = sig
		}
	}
	s.queueThumbs(listingImageHashes(rec.Data))
	if err := s.store.Put(rec); err != nil {
		return err
	}
	s.indexNowAngebot(rec.ID) // R967
	if s.node != nil {
		if data, err := marshalRecord(rec); err == nil {
			_ = s.node.Publish(ctx, p2p.TopicListings, data)
		}
	}
	return nil
}

// shopSpiegelLoeschen: wie deleteListing – signierter Tombstone, damit die
// anderen Nodes das Angebot ebenfalls entfernen.
func (s *Server) shopSpiegelLoeschen(rec *storage.Record) error {
	return s.shopSpiegelLoeschenMit(rec, true)
}

// shopSpiegelLoeschenMit: bilderWeg=false lässt die Bilder im FileStore – beim
// Zusammenführen teilen sich die Angebote eines Produkts dieselben Bilder.
func (s *Server) shopSpiegelLoeschenMit(rec *storage.Record, bilderWeg bool) error {
	if s.fileStore != nil && bilderWeg {
		if hashes, ok := rec.Data["image_hashes"].([]any); ok {
			for _, h := range hashes {
				if hs, ok := h.(string); ok && len(hs) == 64 {
					s.fileStore.RemoveFromIndex(hs)
				}
			}
		}
	}
	if err := s.store.Delete(storage.RecordListing, rec.ID); err != nil {
		return err
	}
	if s.node != nil {
		now := time.Now()
		tomb := &storage.Record{
			ID:        rec.ID,
			Type:      storage.RecordListing,
			OwnerID:   rec.OwnerID,
			CreatedAt: rec.CreatedAt,
			UpdatedAt: now,
			DeletedAt: &now,
			Data:      rec.Data,
		}
		if sig, err := s.node.SignData(tomb.ZumUnterschreiben()); err == nil {
			tomb.Signature = sig
		}
		_ = s.store.PutSynced(tomb)
		s.indexNowAngebot(rec.ID) // R967
		if data, err := marshalRecord(tomb); err == nil {
			_ = s.node.Publish(context.Background(), p2p.TopicListings, data)
		}
	}
	return nil
}
