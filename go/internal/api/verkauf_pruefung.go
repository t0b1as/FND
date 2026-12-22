package api

// R990: Verkäufe prüfen, bevor sie den Bestand ändern.
//
// Bis R989 genügte die Behauptung: Jeder Node konnte einem anderen „dein
// Angebot ist verkauft“ melden (oder einen Kaufvermerk in den Abgleich geben),
// und der Bestand fiel, bis das Angebot verschwand.
//
//   - Kauf mit FND: Die Kauf-Kennung ist die der Hinterlegung auf der Chain.
//     Sie muss dort stehen, zu diesem Angebot gehören und den Preis decken.
//   - Kauf mit PayPal: Davon weiß die Chain nichts. Der Bestand ändert sich nur
//     auf die Meldung eines vertrauten Nodes – dieser Node selbst, ein Node im
//     Heimnetz oder einer mit demselben Verbundschlüssel (FUNDUS_CLUSTER_KEY).
//     Bei anderen fragt der Node selbst bei PayPal nach (R991); lässt sich der
//     Kauf dort nicht bestätigen, erscheint er als „bitte prüfen“ und ändert nichts.

import (
	"crypto/hmac"
	"fmt"
	"math"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/fundus/node/internal/chain"
	"github.com/fundus/node/internal/storage"
	"lukechampine.com/blake3"
)

// kaufKennungNorm: ohne Vorsätze, klein.
func kaufKennungNorm(tx string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(tx), "purchase-"), "0x"))
}

func istPayPalKauf(tx string) bool { return strings.HasPrefix(tx, "pp") }

// eigeneKaeufe: hier abgeschlossene Käufe. Bei einem FND-Kauf vergehen einige
// Sekunden, bis die Hinterlegung im Block steht; solange zählt der eigene
// Vermerk für die Anzeige.
var eigeneKaeufe sync.Map

// verkaufGedeckt prüft einen FND-Kauf gegen die Chain und liefert die Stückzahl,
// die die Hinterlegung höchstens deckt (0 = kein gültiger Kauf).
func verkaufGedeckt(esc chain.Escrow, d map[string]any, n int) int {
	if d == nil || n < 1 || esc.Amount == nil {
		return 0
	}
	if want, ok := angebotInhaltsHash(d); !ok || want != esc.ContentHash {
		return 0
	}
	// Kleinster Stückpreis: Die gewählte Ausführung steht nicht auf der Chain.
	preis, _ := toFloatOK(d["price_min"])
	for _, v := range variantenLesen(d) {
		if v.Preis > 0 && (preis <= 0 || v.Preis < preis) {
			preis = v.Preis
		}
	}
	if preis <= 0 {
		return n // ohne Preis (Verhandlungssache) deckt jede Hinterlegung
	}
	betrag, _ := new(big.Float).Quo(new(big.Float).SetInt(esc.Amount), big.NewFloat(chain.UFNDPerFND)).Float64()
	// Der Preis kann seit dem Kauf gestiegen sein – bis zum Doppelten zählt.
	hoechstens := int(math.Floor(betrag/(preis*0.5) + 1e-9))
	if hoechstens < n {
		n = hoechstens
	}
	return n
}

// kaufGeprueft: Stückzahl, die für diesen Kauf vom Bestand abgeht (0 = nichts).
// von ist der meldende bzw. unterschreibende Node.
func (s *Server) kaufGeprueft(tx, listingID string, n int, d map[string]any, von, beweis string) int {
	tx = kaufKennungNorm(tx)
	if istPayPalKauf(tx) {
		if s.verkaufVertraut(von, tx, listingID, n, beweis) {
			return n
		}
		return 0
	}
	if s.chain == nil {
		return 0
	}
	id, err := hash32FromHex(tx)
	if err != nil {
		return 0
	}
	esc, ok := s.chain.GetEscrow(id)
	if !ok {
		return 0
	}
	return verkaufGedeckt(esc, d, n)
}

// angebotInhaltsHash: der Inhalts-Hash, den ein Kauf dieses Angebots in die
// Hinterlegung schreibt (alte Angebote ohne gespeicherten: berechnet, wie in
// contractOpen).
func angebotInhaltsHash(d map[string]any) ([32]byte, bool) {
	if ch, _ := d["content_hash"].(string); ch != "" {
		h, err := hash32FromHex(trimHexPrefix(ch))
		return h, err == nil
	}
	return blake3.Sum256([]byte(fmt.Sprintf("%v|%v|%v|%v|%v",
		d["title"], d["description"], d["category"], d["condition"], d["image_hashes"]))), true
}

func verkaufAufgabe(tx, listingID string, n int) string {
	return fmt.Sprintf("verkauf|%s|%s|%d", kaufKennungNorm(tx), listingID, n)
}

// verkaufNachweis: Beleg des Verbundschlüssels, "" ohne Schlüssel.
func (s *Server) verkaufNachweis(tx, listingID string, n int) string {
	if k := s.clusterKey(); k != "" {
		return nachweis(k, verkaufAufgabe(tx, listingID, n))
	}
	return ""
}

func (s *Server) verkaufVertraut(von, tx, listingID string, n int, beweis string) bool {
	if von != "" && von == s.nodeID() {
		return true
	}
	if soll := s.verkaufNachweis(tx, listingID, n); soll != "" && beweis != "" && hmac.Equal([]byte(soll), []byte(beweis)) {
		return true
	}
	if h, ok := interface{}(s.node).(interface{ PeerImHeimnetz(string) bool }); ok && von != "" {
		return h.PeerImHeimnetz(von)
	}
	return false
}

// kaufVermerkSpeichern legt einen eigenen Kaufvermerk ab, von diesem Node
// unterschrieben: So wissen andere, wer den Kauf bezeugt.
func (s *Server) kaufVermerkSpeichern(tx, listingID string, n int, daten map[string]any) {
	tx = kaufKennungNorm(tx)
	eigeneKaeufe.Store(tx, struct{}{})
	if b := s.verkaufNachweis(tx, listingID, n); b != "" {
		daten["nachweis"] = b
	}
	rec := &storage.Record{ID: "purchase-" + tx, Type: storage.RecordPurchase, OwnerID: s.nodeID(),
		CreatedAt: time.Now(), UpdatedAt: time.Now(), Data: daten}
	if s.node != nil {
		if sig, err := s.node.SignData(rec.ZumUnterschreiben()); err == nil {
			rec.Signature = sig
		}
	}
	_ = s.store.Put(rec)
	invalidatePurchaseIndex()
}

// verkaufMeldungBearbeiten: Eine Meldung ist eingetroffen. Ein FND-Kauf steht
// meist erst Sekunden später im Block – dann wird einige Male nachgesehen.
// (Gelingt es nicht, holt reconcileOwnListings den Abzug später nach.)
func (s *Server) verkaufMeldungBearbeiten(peerID string, m listingSoldMsg) bool {
	rec, err := s.store.Get(storage.RecordListing, m.ListingID)
	if err != nil || rec == nil || rec.Data == nil || rec.OwnerID != s.nodeID() {
		return false
	}
	n := m.Quantity
	if n < 1 {
		n = 1
	}
	tx := kaufKennungNorm(m.Tx)
	if appliedTxs(rec.Data)[tx] {
		return true
	}
	if ab := s.kaufGeprueft(tx, m.ListingID, n, rec.Data, peerID, m.Nachweis); ab > 0 {
		s.applySale(m.ListingID, tx, ab)
		if istPayPalKauf(tx) && m.PayPal != nil && m.PayPal.ListingID == m.ListingID {
			s.mpVerkaufVermerken(rec.Data, *m.PayPal)
		}
		return true
	}
	if istPayPalKauf(tx) {
		if m.PayPal == nil || m.PayPal.ListingID != m.ListingID || !verkaufWartenBelegen() {
			return false
		}
		// R991: nicht glauben, sondern PayPal fragen (paypal_nachschlagen.go).
		daten := rec.Data
		s.safeGo("paypal-nachschlagen", func() {
			defer verkaufWartenFrei()
			s.paypalMeldungPruefen(peerID, m, tx, n, daten)
		})
		return true
	}
	if _, err := hash32FromHex(tx); err != nil || !verkaufWartenBelegen() {
		return false
	}
	s.safeGo("verkauf-nachsehen", func() {
		defer verkaufWartenFrei()
		for i := 0; i < 12; i++ {
			time.Sleep(verkaufWarteTakt)
			r, err := s.store.Get(storage.RecordListing, m.ListingID)
			if err != nil || r == nil || r.Data == nil {
				return
			}
			if ab := s.kaufGeprueft(tx, m.ListingID, n, r.Data, peerID, ""); ab > 0 {
				s.applySale(m.ListingID, tx, ab)
				return
			}
		}
	})
	return true
}

var (
	verkaufMu        sync.Mutex
	verkaufWartend   int
	verkaufUnbekannt []time.Time // Meldungen unbekannter Nodes in der letzten Stunde
	verkaufJePeer    = map[string]time.Time{}
	verkaufWarteTakt = 5 * time.Second
)

func verkaufWartenBelegen() bool {
	verkaufMu.Lock()
	defer verkaufMu.Unlock()
	if verkaufWartend >= 40 {
		return false
	}
	verkaufWartend++
	return true
}

func verkaufWartenFrei() {
	verkaufMu.Lock()
	verkaufWartend--
	verkaufMu.Unlock()
}

// verkaufUngeprueftErlaubt drosselt Meldungen unbekannter Nodes: je Node eine
// in zwei Minuten, insgesamt zehn je Stunde (jede löst eine Push-Meldung aus).
func verkaufUngeprueftErlaubt(peerID string) bool {
	verkaufMu.Lock()
	defer verkaufMu.Unlock()
	jetzt := time.Now()
	frisch := verkaufUnbekannt[:0]
	for _, t := range verkaufUnbekannt {
		if jetzt.Sub(t) < time.Hour {
			frisch = append(frisch, t)
		}
	}
	verkaufUnbekannt = frisch
	for p, t := range verkaufJePeer {
		if jetzt.Sub(t) > 2*time.Minute {
			delete(verkaufJePeer, p)
		}
	}
	if _, da := verkaufJePeer[peerID]; da || len(verkaufUnbekannt) >= 10 {
		return false
	}
	verkaufJePeer[peerID] = jetzt
	verkaufUnbekannt = append(verkaufUnbekannt, jetzt)
	return true
}

// mpVerkaufKuerzen begrenzt die Texte einer fremden Meldung.
func mpVerkaufKuerzen(v mpVerkauf) mpVerkauf {
	k := func(t string, n int) string { return kiKuerzen(strings.Join(strings.Fields(t), " "), n) }
	v.Bestellung, v.Zahlung, v.ListingID = k(v.Bestellung, 40), k(v.Zahlung, 40), k(v.ListingID, 200)
	v.Titel, v.BetragEUR, v.Name, v.Email, v.Modus = k(v.Titel, 120), k(v.BetragEUR, 16), k(v.Name, 80), k(v.Email, 127), k(v.Modus, 12)
	if v.Zeit <= 0 || v.Zeit > time.Now().Unix()+600 {
		v.Zeit = time.Now().Unix()
	}
	a := map[string]string{}
	for _, f := range []string{"address_line_1", "address_line_2", "postal_code", "admin_area_2", "admin_area_1", "country_code"} {
		if t := v.Adresse[f]; t != "" {
			a[f] = k(t, 120)
		}
	}
	v.Adresse = a
	return v
}
