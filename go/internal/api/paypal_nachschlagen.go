package api

// R991: PayPal-Verkauf selbst nachschlagen.
//
// Bezahlt ein Käufer auf einem anderen Node, meldet dieser den Verkauf. Ist auf
// beiden Nodes derselbe PayPal-Zugang hinterlegt, muss der Verkäufer-Node das
// nicht glauben: Er fragt PayPal nach der Bestellung. Angebot und Stückzahl
// stehen dort in den Positionen (so legt marktplatzPayPalBestellung sie an).

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fundus/node/internal/storage"
	"go.uber.org/zap"
)

// paypalKaufKennung: Kennung des Kaufvermerks je Zahlung, Angebot und Ausführung.
func paypalKaufKennung(zahlung, listingID, variante string) string {
	k := zahlung + "|" + listingID
	if variante != "" { // R961: je Ausführung ein eigener Kaufvermerk
		k += "|" + strings.ToLower(variante)
	}
	sum := sha256.Sum256([]byte(k))
	return "pp" + hex.EncodeToString(sum[:])[:40]
}

// paypalBestellungDeckt prüft die Antwort von PayPal: bezahlt, in Euro, an den
// Empfänger dieses Angebots, mit diesem Angebot in dieser Menge – und die
// gemeldete Kauf-Kennung gehört genau zu dieser Zahlung. nil = in Ordnung.
func paypalBestellungDeckt(antwort map[string]any, tx, listingID string, n int, d map[string]any, empfaenger string) error {
	if aeroText(antwort, "status") != "COMPLETED" {
		return fmt.Errorf("Bestellung ist nicht bezahlt (%s)", aeroText(antwort, "status"))
	}
	varianten := []string{""}
	for _, v := range variantenLesen(d) {
		varianten = append(varianten, v.Name)
	}
	grund := fmt.Errorf("Bestellung enthält keine passende Zahlung")
	for _, x := range anyListe(antwort["purchase_units"]) {
		pu := mapAus(x)
		// Empfänger: PayPal nennt E-Mail und/oder Händlerkonto-ID.
		payee := mapAus(pu["payee"])
		mail, konto := aeroText(payee, "email_address"), aeroText(payee, "merchant_id")
		if empfaenger == "" || (!strings.EqualFold(mail, empfaenger) && !strings.EqualFold(konto, empfaenger)) {
			grund = fmt.Errorf("Zahlung ging an einen anderen Empfänger")
			continue
		}
		menge := 0
		for _, p := range anyListe(pu["items"]) {
			m := mapAus(p)
			if aeroText(m, "sku") != kiKuerzen(listingID, 120) {
				continue
			}
			if k, err := strconv.Atoi(aeroText(m, "quantity")); err == nil && k > 0 {
				menge += k
			}
		}
		if n < 1 || menge < n {
			grund = fmt.Errorf("Bestellung enthält %d Stück dieses Angebots, gemeldet sind %d", menge, n)
			continue
		}
		for _, c := range anyListe(mapAus(pu["payments"])["captures"]) {
			cm := mapAus(c)
			if aeroText(cm, "status") != "COMPLETED" || aeroText(mapAus(cm["amount"]), "currency_code") != "EUR" {
				continue // etwa zurückgezahlt
			}
			for _, v := range varianten {
				if paypalKaufKennung(aeroText(cm, "id"), listingID, v) == tx {
					return nil
				}
			}
			grund = fmt.Errorf("Kauf-Kennung gehört nicht zu dieser Zahlung")
		}
	}
	return grund
}

// Ergebnisse der Nachfrage: bestätigte Käufe und wann zuletzt vergeblich
// gefragt wurde.
var (
	ppBelegt   sync.Map // tx|Angebot|Menge → struct{}
	ppGefragt  = map[string]time.Time{}
	ppGefragtM sync.Mutex
)

func ppSchluessel(tx, listingID string, n int) string {
	return tx + "|" + listingID + "|" + strconv.Itoa(n)
}

// paypalNachschlagen fragt PayPal. moeglich=false: kein Zugang hinterlegt oder
// PayPal kennt die Bestellung unter diesem Zugang nicht.
func (s *Server) paypalNachschlagen(bestellung, tx, listingID string, n int, d map[string]any) (ok, moeglich bool, grund string) {
	pp := s.hotspotPayPalLesen()
	if pp.ClientID == "" || pp.Secret == "" {
		return false, false, "kein PayPal-Zugang auf diesem Node"
	}
	if !reBestellung.MatchString(bestellung) {
		return false, false, "keine gültige Bestellnummer"
	}
	antwort, code, err := s.paypalLesen(pp, "/v2/checkout/orders/"+bestellung)
	if err != nil {
		return false, true, "PayPal nicht erreichbar"
	}
	if code == 404 || code == 403 || code == 422 {
		return false, false, "PayPal kennt die Bestellung unter dem Zugang dieses Nodes nicht"
	}
	if code/100 != 2 {
		return false, true, fmt.Sprintf("PayPal antwortet mit %d", code)
	}
	empf, _ := paypalEmpfaengerNorm(s.paypalEffektiv(d))
	if err := paypalBestellungDeckt(antwort, tx, listingID, n, d, empf); err != nil {
		return false, false, err.Error()
	}
	ppBelegt.Store(ppSchluessel(tx, listingID, n), struct{}{})
	return true, true, ""
}

// paypalVermerkPruefen: für Kaufvermerke aus dem Abgleich (die direkte Meldung
// kam nicht an). Antwortet sofort aus dem Gedächtnis und fragt sonst im
// Hintergrund nach – höchstens alle zehn Minuten je Kauf.
func (s *Server) paypalVermerkPruefen(rec *storage.Record, tx, listingID string, n int) int {
	k := ppSchluessel(tx, listingID, n)
	if _, ok := ppBelegt.Load(k); ok {
		return n
	}
	bestellung, _ := rec.Data["bestellung"].(string)
	if bestellung == "" {
		return 0
	}
	l, err := s.store.Get(storage.RecordListing, listingID)
	if err != nil || l == nil || l.Data == nil || l.DeletedAt != nil || l.OwnerID != s.nodeID() || appliedTxs(l.Data)[tx] {
		return 0 // nur der Verkäufer-Node fragt
	}
	ppGefragtM.Lock()
	if len(ppGefragt) > 500 {
		ppGefragt = map[string]time.Time{}
	}
	juengst := time.Since(ppGefragt[k]) < 10*time.Minute
	if !juengst {
		ppGefragt[k] = time.Now()
	}
	ppGefragtM.Unlock()
	if juengst || !verkaufWartenBelegen() {
		return 0
	}
	s.safeGo("paypal-vermerk", func() {
		defer verkaufWartenFrei()
		if ok, _, _ := s.paypalNachschlagen(bestellung, tx, listingID, n, l.Data); ok {
			invalidatePurchaseIndex() // der nächste Durchlauf zieht den Bestand ab
		}
	})
	return 0
}

// paypalMeldungPruefen bearbeitet die Meldung eines nicht vertrauten Nodes:
// bei PayPal nachschlagen, sonst als „bitte prüfen“ vermerken.
func (s *Server) paypalMeldungPruefen(peerID string, m listingSoldMsg, tx string, n int, d map[string]any) {
	grund := ""
	for versuch := 0; versuch < 3; versuch++ {
		if versuch > 0 {
			time.Sleep(4 * verkaufWarteTakt)
		}
		ok, moeglich, g := s.paypalNachschlagen(m.PayPal.Bestellung, tx, m.ListingID, n, d)
		if ok {
			if s.applySale(m.ListingID, tx, n) {
				s.mpVerkaufVermerken(d, mpVerkaufKuerzen(*m.PayPal))
			}
			if s.log != nil {
				s.log.Info("PayPal-Verkauf bei PayPal bestätigt", zap.String("listing", m.ListingID), zap.String("bestellung", m.PayPal.Bestellung))
			}
			return
		}
		if grund = g; !moeglich {
			break
		}
	}
	if !verkaufUngeprueftErlaubt(peerID) {
		return
	}
	v := mpVerkaufKuerzen(*m.PayPal)
	v.Ungeprueft, v.Grund = true, grund
	s.mpVerkaufVermerken(d, v)
	if s.log != nil {
		s.log.Warn("PayPal-Verkauf nicht bestätigt – Bestand unverändert",
			zap.String("listing", m.ListingID), zap.String("peer", peerID), zap.String("grund", grund))
	}
}
