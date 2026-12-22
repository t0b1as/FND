package api

// Node-zu-Node-Swap-Koordination.
//
// Ablauf im echten Betrieb:
//  1. Der Verkäufer stellt eine Verkaufs-Order ein und HINTERLEGT dabei seine
//     Schlüssel (Solana + FND-Seed). Der Node hält sie im RAM, gebunden an die
//     Order-ID, bis die Order erfüllt oder gecancelt wird.
//  2. Der Käufer klickt auf die Order → sein Node erzeugt das Geheimnis und
//     kontaktiert den Verkäufer-Node per P2P (SwapInitProtocol) mit dem
//     Hashlock und seinen Adressen.
//  3. Der Verkäufer-Node startet daraufhin seine Orchestrator-Seite (seller)
//     mit den hinterlegten Schlüsseln. Der Käufer-Node startet die buyer-Seite.
//  4. Der Orchestrator fährt den atomaren Swap wie gehabt.

import (
	"fmt"
	"bytes"
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"

	"github.com/gagliardetto/solana-go"
	"go.uber.org/zap"
	"lukechampine.com/blake3"
)

// SwapInitProtocol: Käufer → Verkäufer, "starte deine Seite für diesen Swap".
const SwapInitProtocol = "/fundus/swap-init/1.0.0"

// depositedKeys hält die vom Verkäufer hinterlegten Schlüssel je Order.
type depositedKeys struct {
	solKey  solana.PrivateKey
	fndSeed []string
	solAddr string
	fndAddr string
	amountSOL float64
	amountFND float64
}

func (d *depositedKeys) wipe() {
	for i := range d.solKey {
		d.solKey[i] = 0
	}
	d.fndSeed = nil
}

// swapCoordinator verwaltet hinterlegte Verkäufer-Keys und das P2P-Protokoll.
type swapCoordinator struct {
	mu            sync.Mutex
	deposits      map[string]*depositedKeys // orderID → Keys
	activeMatches map[string]bool           // orderID → Auto-Swap läuft
	activeSince   map[string]time.Time      // orderID → Start des Auto-Swaps (Wächter)
	backoff       map[string]time.Time      // "meine|fremde" → nicht vor diesem Zeitpunkt erneut
	server        *Server
}

func newSwapCoordinator(s *Server) *swapCoordinator {
	return &swapCoordinator{
		deposits:      make(map[string]*depositedKeys),
		activeMatches: make(map[string]bool),
		activeSince:   make(map[string]time.Time),
		backoff:       make(map[string]time.Time),
		server:        s,
	}
}

// registerProtocol hängt den Swap-Init-Handler an den p2pNode.
func (sc *swapCoordinator) registerProtocol(node p2pNode) {
	node.RegisterProtocol(SwapInitProtocol, func(peerID string, data []byte) []byte {
		return sc.handleSwapInit(peerID, data)
	})
}

// depositKeys legt die Verkäufer-Schlüssel für eine Order ab.
func (sc *swapCoordinator) depositKeys(orderID string, k *depositedKeys) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	sc.deposits[orderID] = k
	sc.saveDepositsLocked() // übersteht Neustarts (verschlüsselt)
}

// releaseKeys entfernt und nullt die Schlüssel einer Order (Cancel/Erfüllung).
func (sc *swapCoordinator) releaseKeys(orderID string) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if k, ok := sc.deposits[orderID]; ok {
		k.wipe()
		delete(sc.deposits, orderID)
		sc.saveDepositsLocked()
	}
}

// swapInitMsg ist die P2P-Nachricht Taker → Maker.
type swapInitMsg struct {
	OrderID       string  `json:"order_id"`
	Hashlock      string  `json:"hashlock"`    // hex
	BuyerSol      string  `json:"buyer_sol"`   // Taker-Empfangsadresse SOL (leer wenn Taker SOL gibt)
	BuyerFnd      string  `json:"buyer_fnd"`   // Taker-Empfangsadresse FND (leer wenn Taker FND gibt)
	AmountSOL     float64 `json:"amount_sol"`
	AmountFND     float64 `json:"amount_fnd"`
	TakerGivesSol bool    `json:"taker_gives_sol"` // true = Taker gibt SOL, Maker gibt FND
	// Programm-ID des Käufers: muss mit der des Anbieters übereinstimmen, sonst
	// suchen beide an verschiedenen Kontoadressen (leer = älterer Käufer).
	ProgramID string `json:"program_id,omitempty"`
}

// handleSwapInit läuft auf dem VERKÄUFER-Node: startet dessen Orchestrator-Seite.
func (sc *swapCoordinator) handleSwapInit(peerID string, data []byte) []byte {
	var msg swapInitMsg
	if err := json.Unmarshal(data, &msg); err != nil {
		return []byte(`{"ok":false,"error":"ungültige Nachricht"}`)
	}
	sc.mu.Lock()
	k, ok := sc.deposits[msg.OrderID]
	sc.mu.Unlock()
	if !ok {
		return []byte(`{"ok":false,"error":"keine hinterlegten Schlüssel für diese Order"}`)
	}
	hash, err := hash32FromHex(msg.Hashlock)
	if err != nil {
		return []byte(`{"ok":false,"error":"ungültiger Hashlock"}`)
	}
	// Gleiches Solana-Programm? Und funktioniert es hier überhaupt?
	if my := sc.server.swapMgr.htlcProgramID; msg.ProgramID != "" && msg.ProgramID != my {
		b, _ := json.Marshal(map[string]any{"ok": false, "error": fmt.Sprintf(
			"Solana-Programm passt nicht (Käufer %.8s…, Anbieter %.8s…) – FUNDUS_SWAP_HTLC_PROGRAM auf beiden Pis prüfen", msg.ProgramID, my)})
		return b
	}
	if perr := sc.server.solProgramReady(context.Background()); perr != nil {
		b, _ := json.Marshal(map[string]any{"ok": false, "error": "Anbieter-Node: " + perr.Error()})
		return b
	}

	// Menge und Preis aus der EIGENEN Order – nie aus der Nachricht des Käufers
	// übernehmen (ein manipulierter Node könnte sonst mehr FND anfragen oder
	// einen niedrigeren SOL-Betrag nennen).
	ord, found := sc.server.orderBook.FindOrder(msg.OrderID)
	if !found || !ord.isActive() {
		return []byte(`{"ok":false,"error":"Order nicht mehr aktiv"}`)
	}
	if !sc.server.sameSolNet(ord) {
		return []byte(`{"ok":false,"error":"Order gehört zu einem anderen Solana-Netz"}`)
	}
	if msg.TakerGivesSol != (ord.Side == OrderSell) {
		return []byte(`{"ok":false,"error":"Handelsrichtung passt nicht zur Order"}`)
	}
	swapID := "seller-" + msg.OrderID + "-" + msg.Hashlock[:8]
	amountFND := msg.AmountFND
	if !(amountFND > 0) {
		return []byte(`{"ok":false,"error":"Menge ungültig"}`)
	}
	// R991: Eine Anfrage reserviert Bestand, ohne dass der Käufer schon etwas
	// gesperrt hat. Je Node deshalb nur wenige zugleich.
	if !swapAnfrageErlaubt(peerID, msg.OrderID, swapID) {
		return []byte(`{"ok":false,"error":"Zu viele offene Kaufanfragen von diesem Node – bitte erst abschließen oder später erneut versuchen"}`)
	}
	// Teilmenge reservieren (bis zum Ende dieses Swaps), damit parallele
	// Teilkäufe nicht mehr verkaufen, als die Order hergibt.
	if avail, ok := reserveOrderPart(msg.OrderID, swapID, amountFND, ord.AmountFND); !ok {
		b, _ := json.Marshal(map[string]any{"ok": false,
			"error": fmt.Sprintf("Order nicht mehr in dieser Menge verfügbar – frei: %.4f FND", avail)})
		return b
	}
	amountSOL := amountFND * ord.PriceSOL // gleiche Formel wie beim Käufer
	// Push an den Ersteller der Order: Kaufanfrage; Swap gehört ihm (für "abgeschlossen").
	setSwapOwner(swapID, ord.Creator)
	if ord.Side == OrderSell {
		sc.server.notifyUser(ord.Creator, "trades", "🛒 Deine Order wurde gekauft",
			fmt.Sprintf("Jemand hat %.4f FND aus deiner Order gekauft – die Abwicklung läuft automatisch.", amountFND),
			"/shop", "swap-"+swapID, true)
	} else {
		sc.server.notifyUser(ord.Creator, "trades", "🛒 Deine Order wurde bedient",
			fmt.Sprintf("Jemand hat dir %.4f FND verkauft – die Abwicklung läuft automatisch.", amountFND),
			"/shop", "swap-"+swapID, true)
	}

	// Verkäufer-Seite starten. Der Maker gibt das Gegenteil dessen, was der
	// Taker gibt: Taker gibt SOL → Maker gibt FND, und umgekehrt.
	makerGiveChain := "fnd"
	if !msg.TakerGivesSol {
		makerGiveChain = "sol"
	}
	ss := &swapSession{
		swapID:          swapID,
		orderID:         msg.OrderID,
		isTaker:         false,
		giveChain:       makerGiveChain,
		solKey:          k.solKey,
		fndSeed:         k.fndSeed,
		secretHash:      hash,
		counterpartySol: msg.BuyerSol,
		counterpartyFnd: msg.BuyerFnd,
		amountSOL:       amountSOL,
		amountFND:       amountFND,
	}
	// Eigene Empfangsadressen aus der eigenen Order (der Maker empfängt auf der
	// Kette, die er NICHT weggibt, und braucht dort die Adresse zum Lock-Finden).
	if s := sc.server; s.orderBook != nil {
		if ord, ok := s.orderBook.FindOrder(msg.OrderID); ok {
			ss.ownSol = ord.SolAddress
			ss.ownFnd = ord.FndAddress
		}
	}
	// Swap-Objekt zur Statusanzeige anlegen.
	s := sc.server
	s.swapMgr.mu.Lock()
	s.swapMgr.swaps[ss.swapID] = &Swap{
		ID: ss.swapID, OrderID: msg.OrderID, Phase: SwapInitiated,
		Hashlock: msg.Hashlock, AmountFND: amountFND, AmountSOL: amountSOL,
		Buyer: msg.BuyerFnd, BuyerSol: msg.BuyerSol, Seller: ord.FndAddress, SellerSol: ord.SolAddress,
		CreatedAt: time.Now().Unix(),
	}
	s.swapMgr.mu.Unlock()
	s.orch.startSwap(ss)

	return []byte(`{"ok":true,"swap_id":"` + ss.swapID + `"}`)
}

// triggerRemoteSwap läuft auf dem KÄUFER-Node: benachrichtigt den Verkäufer und
// startet die eigene (buyer) Seite.
func (sc *swapCoordinator) triggerRemoteSwap(ctx context.Context, node p2pNode,
	sellerPeerID string, msg swapInitMsg, buyerSolKey solana.PrivateKey,
	buyerFndSeed []string, secret [32]byte, sellerSol, sellerFnd string, takerGivesSol bool, takerOwnOrderID string) error {

	// 1. Maker benachrichtigen und dessen Antwort prüfen.
	payload, _ := json.Marshal(msg)
	resp, err := node.SendAndReceive(ctx, sellerPeerID, SwapInitProtocol, payload)
	if err != nil {
		return err
	}
	// Wenn der Maker die Anfrage ablehnt (z.B. keine Keys hinterlegt), abbrechen —
	// sonst sperrt der Taker sinnlos und muss auf den Refund warten.
	if bytes.Contains(resp, []byte(`"ok":false`)) {
		var e struct{ Error string `json:"error"` }
		_ = json.Unmarshal(resp, &e)
		if e.Error == "" {
			e.Error = "Maker hat die Swap-Anfrage abgelehnt"
		}
		return &swapErr{"Maker: " + e.Error}
	}

	// 2. Eigene (Taker) Seite starten. Give-Chain = was wir weggeben.
	hash, err := hash32FromHex(msg.Hashlock)
	if err != nil {
		return err
	}
	takerGiveChain := "sol"
	if !takerGivesSol {
		takerGiveChain = "fnd"
	}
	ss := &swapSession{
		swapID:          "buyer-" + msg.OrderID + "-" + msg.Hashlock[:8],
		orderID:         msg.OrderID,
		isTaker:         true,
		giveChain:       takerGiveChain,
		solKey:          buyerSolKey,
		fndSeed:         buyerFndSeed,
		secret:          secret,
		secretHash:      hash,
		counterpartySol: sellerSol,
		counterpartyFnd: sellerFnd,
		amountSOL:       msg.AmountSOL,
		amountFND:       msg.AmountFND,
		ownSol:          msg.BuyerSol, // eigene Empfangsadressen des Takers
		ownFnd:          msg.BuyerFnd,
		takerOwnOrderID: takerOwnOrderID,
	}
	sc.rememberTaker(ss) // Geheimnis + Einlöse-Schlüssel verschlüsselt sichern (übersteht Neustart)
	s := sc.server
	s.swapMgr.mu.Lock()
	s.swapMgr.swaps[ss.swapID] = &Swap{
		ID: ss.swapID, OrderID: msg.OrderID, Phase: SwapInitiated,
		Hashlock: msg.Hashlock, AmountFND: msg.AmountFND, AmountSOL: msg.AmountSOL,
		Buyer: msg.BuyerFnd, BuyerSol: msg.BuyerSol, Seller: sellerFnd, SellerSol: sellerSol,
		CreatedAt: time.Now().Unix(),
	}
	s.swapMgr.mu.Unlock()
	s.orch.startSwap(ss)
	return nil
}

// ── Automatisches Matching ───────────────────────────────────────────────────
//
// Der Node prüft periodisch, ob eine seiner eigenen offenen Orders (für die
// Keys hinterlegt sind) zu einer fremden Order passt. Bei einem Treffer löst er
// den Swap automatisch aus — ohne Klick.
//
// Doppel-Auslösung vermeiden: Nur die NEUERE Order löst aus (sie ist der Taker,
// der die ältere Order annimmt). Bei Gleichstand entscheidet die kleinere ID.
// So startet garantiert nur eine Seite den Swap.

const matchInterval = 6 * time.Second

// Serieller Auto-Matcher (Neuaufbau nach R257): Früher startete jeder Takt
// beliebig viele Swaps parallel, wiederholte gescheiterte Paare alle 6 s und
// hielt Sperren hängender Swaps für immer – das hat Nodes aufgehängt. Jetzt:
//   - höchstens EIN automatischer Swap gleichzeitig,
//   - Wächter gibt einen Swap nach autoSwapTimeout frei,
//   - gescheiterte Paare werden autoSwapBackoff lang nicht erneut versucht,
//   - ein Panic im Matcher reißt den Node nicht mit.
const (
	autoSwapTimeout = 15 * time.Minute
	autoSwapBackoff = 5 * time.Minute
)

// runMatcher startet die periodische Matching-Schleife.
func (sc *swapCoordinator) runMatcher() {
	go func() {
		tick := time.NewTicker(matchInterval)
		defer tick.Stop()
		for range tick.C {
			sc.safeMatchOnce()
		}
	}()
}

func (sc *swapCoordinator) safeMatchOnce() {
	defer func() {
		if r := recover(); r != nil && sc.server.log != nil {
			sc.server.log.Error("Auto-Match: Panic abgefangen", zap.Any("panic", r))
		}
	}()
	sc.matchOnce()
}

// autoBusy prüft (und bereinigt per Wächter), ob gerade ein Auto-Swap läuft.
func (sc *swapCoordinator) autoBusy() bool {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	now := time.Now()
	for id := range sc.activeMatches {
		since, ok := sc.activeSince[id]
		if !ok {
			sc.activeSince[id] = now
			continue
		}
		if now.Sub(since) > autoSwapTimeout {
			delete(sc.activeMatches, id)
			delete(sc.activeSince, id)
			if sc.server.log != nil {
				sc.server.log.Warn("Auto-Match: Swap ohne Abschluss – Sperre durch Wächter freigegeben",
					zap.String("order", id))
			}
		}
	}
	for k, until := range sc.backoff {
		if now.After(until) {
			delete(sc.backoff, k)
		}
	}
	return len(sc.activeMatches) > 0
}

// matchOnce sucht EIN passendes Paar und löst genau einen Swap aus.
func (sc *swapCoordinator) matchOnce() {
	s := sc.server
	if s.orderBook == nil || sc.autoBusy() {
		return
	}
	mine, others := s.orderBook.SnapshotOrders()
	if len(mine) == 0 || len(others) == 0 {
		return
	}
	for _, my := range mine {
		// Nur Orders, für die wir Keys hinterlegt haben (sonst kein Auto-Swap).
		sc.mu.Lock()
		_, hasKeys := sc.deposits[my.ID]
		sc.mu.Unlock()
		if !hasKeys || !my.isActive() {
			continue
		}
		for _, other := range others {
			if !other.isActive() || !ordersMatch(my, other) || !weAreTaker(my, other) {
				continue
			}
			pair := my.ID + "|" + other.ID
			sc.mu.Lock()
			_, blocked := sc.backoff[pair]
			if !blocked {
				sc.activeMatches[my.ID] = true
				sc.activeSince[my.ID] = time.Now()
			}
			sc.mu.Unlock()
			if blocked {
				continue
			}
			if s.log != nil {
				s.log.Info("Auto-Match: löse Swap aus",
					zap.String("myOrder", my.ID[:8]), zap.String("otherOrder", other.ID[:8]),
					zap.Float64("myPrice", my.PriceSOL), zap.Float64("otherPrice", other.PriceSOL))
			}
			go func(my, other *Order, pair string) {
				defer func() {
					if r := recover(); r != nil {
						sc.failAuto(my.ID, pair)
						if s.log != nil {
							s.log.Error("Auto-Match: Panic im Swap abgefangen", zap.Any("panic", r))
						}
					}
				}()
				if !sc.autoTriggerSwap(my, other) {
					sc.failAuto(my.ID, pair)
				}
			}(my, other, pair)
			return // seriell: genau ein Swap pro Takt und gleichzeitig
		}
	}
}

// failAuto gibt die Sperre frei und sperrt das Paar für autoSwapBackoff.
func (sc *swapCoordinator) failAuto(orderID, pair string) {
	sc.mu.Lock()
	delete(sc.activeMatches, orderID)
	delete(sc.activeSince, orderID)
	sc.backoff[pair] = time.Now().Add(autoSwapBackoff)
	sc.mu.Unlock()
}

// ordersMatch prüft, ob zwei Orders zueinander passen (Gegenrichtung + Preis).
func ordersMatch(a, b *Order) bool {
	// Entgegengesetzte Richtung: einer will kaufen, der andere verkaufen.
	if a.Side == b.Side {
		return false
	}
	// Preis: der Käufer muss mindestens den Verkaufspreis bieten.
	var buy, sell *Order
	if a.Side == OrderBuy {
		buy, sell = a, b
	} else {
		buy, sell = b, a
	}
	// buy.PriceSOL = was der Käufer max. zahlt; sell.PriceSOL = was der Verkäufer min. will.
	return buy.PriceSOL >= sell.PriceSOL
}

// weAreTaker entscheidet, ob WIR (my) den Swap auslösen: die neuere Order ist Taker.
func weAreTaker(my, other *Order) bool {
	if my.CreatedAt != other.CreatedAt {
		return my.CreatedAt > other.CreatedAt // wir sind neuer → Taker
	}
	return my.ID > other.ID // Gleichstand: größere ID ist Taker
}

// autoTriggerSwap löst einen Swap für ein automatisches Match aus. WIR sind der
// Taker (unsere Order ist neuer), other ist die Maker-Order. Nutzt unsere
// hinterlegten Keys.
func (sc *swapCoordinator) autoTriggerSwap(my, other *Order) bool {
	s := sc.server
	// Die activeMatches-Sperre wird NICHT hier freigegeben, sondern erst wenn der
	// Swap abgeschlossen ist (in finalizeSwap) oder bei Auslöse-Fehler unten.
	// Sonst würde der nächste matchOnce-Zyklus denselben Swap erneut auslösen,
	// während er noch läuft.

	sc.mu.Lock()
	k := sc.deposits[my.ID]
	sc.mu.Unlock()
	if k == nil {
		return false
	}

	// Richtung: other (Maker) ist die anzunehmende Order. takerGivesSol, wenn
	// die Maker-Order eine Verkaufs-Order ist (Maker verkauft FND → Taker gibt SOL).
	takerGivesSol := other.Side == OrderSell

	// Menge: das Minimum beider offenen Mengen.
	amountFND := my.AmountFND
	if other.AmountFND < amountFND {
		amountFND = other.AmountFND
	}
	if amountFND <= 0 {
		return false
	}
	amountSOL := amountFND * other.PriceSOL

	// Geheimnis erzeugen.
	var secret [32]byte
	_, _ = crand.Read(secret[:])
	hash := blake3.Sum256(secret[:])

	// Taker-Adressen aus unseren hinterlegten Keys ableiten.
	takerSolAddr := ""
	if len(k.solKey) > 0 {
		takerSolAddr = k.solKey.PublicKey().String()
	}
	takerFndAddr := ""
	if len(k.fndSeed) > 0 {
		if addr, ok := s.fndAddressFromSeed(k.fndSeed); ok {
			takerFndAddr = addr
		}
	}

	// Deckung beider Seiten prüfen, bevor wir (als Erst-Sperrer) Mittel binden.
	// Die eigene Order (my) zählt dabei nicht als "gebunden" – sie wird gerade erfüllt.
	fctx, fcancel := context.WithTimeout(context.Background(), 15*time.Second)
	fe := s.checkTakeFunds(fctx, other, amountFND, takerGivesSol, takerSolAddr, takerFndAddr, my.ID)
	fcancel()
	if fe != nil {
		if s.log != nil {
			s.log.Info("Auto-Match übersprungen – nicht gedeckt",
				zap.String("myOrder", my.ID), zap.String("otherOrder", other.ID), zap.String("grund", fe.Msg))
		}
		return false
	}

	msg := swapInitMsg{
		OrderID:       other.ID, // die angenommene (Maker-)Order
		Hashlock:      hex.EncodeToString(hash[:]),
		BuyerSol:      takerSolAddr,
		BuyerFnd:      takerFndAddr,
		AmountSOL:     amountSOL,
		AmountFND:     amountFND,
		TakerGivesSol: takerGivesSol,
		ProgramID: s.swapMgr.htlcProgramID,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err := s.swapCoord.triggerRemoteSwap(ctx, s.orderBook.Node(), other.MakerPeer, msg,
		k.solKey, k.fndSeed, secret, other.SolAddress, other.FndAddress, takerGivesSol, my.ID)
	if s.log != nil {
		if err != nil {
			s.log.Warn("Auto-Match: Swap-Auslösung fehlgeschlagen",
				zap.String("myOrder", my.ID), zap.String("otherOrder", other.ID),
				zap.String("peer", other.MakerPeer), zap.Error(err))
		} else {
			s.log.Info("Auto-Match: Swap ausgelöst",
				zap.String("myOrder", my.ID), zap.String("otherOrder", other.ID),
				zap.Float64("amount", amountFND))
		}
	}
	// Bei Auslöse-Fehler gibt der Aufrufer die Sperre frei (mit Backoff).
	// Bei Erfolg bleibt sie, bis der Orchestrator den Swap abschließt – oder
	// der Wächter nach autoSwapTimeout eingreift.
	return err == nil
}

// ── Reservierung von Teilmengen ─────────────────────────────────────────────
// Bis ein Swap endet, ist seine Menge reserviert. Reduziert wird die Order
// erst beim Verrechnen (settleOrder); dazwischen verhindert die Reservierung,
// dass zwei Käufer zusammen mehr kaufen, als die Order hergibt.

type orderReservation struct {
	amount float64
	since  time.Time
}

var (
	reservMu sync.Mutex
	reserv   = map[string]map[string]orderReservation{} // orderID → swapID → Reservierung
)

// reserveOrderPart reserviert amount für swapID; liefert die freie Menge und ob es klappte.
func reserveOrderPart(orderID, swapID string, amount, orderAmount float64) (float64, bool) {
	reservMu.Lock()
	defer reservMu.Unlock()
	m := reserv[orderID]
	if m == nil {
		m = map[string]orderReservation{}
		reserv[orderID] = m
	}
	used := 0.0
	for id, r := range m {
		if time.Since(r.since) > 72*time.Hour { // verwaiste Reservierung (Absturz o.ä.)
			delete(m, id)
			continue
		}
		used += r.amount
	}
	free := orderAmount - used
	if amount > free+0.00000001 {
		return free, false
	}
	m[swapID] = orderReservation{amount: amount, since: time.Now()}
	return free - amount, true
}

// releaseOrderPart gibt die Reservierung eines Swaps frei.
func releaseOrderPart(orderID, swapID string) {
	reservMu.Lock()
	defer reservMu.Unlock()
	if m := reserv[orderID]; m != nil {
		delete(m, swapID)
		if len(m) == 0 {
			delete(reserv, orderID)
		}
	}
}

// ── Drosselung der Kaufanfragen je Node (R991) ──────────────────────────────

const (
	swapOffenJeNode  = 10
	swapStundeJeNode = 40
)

type swapAnfrage struct {
	order, swap string
	seit        time.Time
}

var (
	swapAnfragenMu sync.Mutex
	swapAnfragen   = map[string][]swapAnfrage{} // Node → Anfragen der letzten Stunde
)

func orderPartReserviert(orderID, swapID string) bool {
	reservMu.Lock()
	defer reservMu.Unlock()
	_, ok := reserv[orderID][swapID]
	return ok
}

// swapAnfrageErlaubt zählt offene (noch reservierte) und jüngste Anfragen.
func swapAnfrageErlaubt(peerID, orderID, swapID string) bool {
	swapAnfragenMu.Lock()
	defer swapAnfragenMu.Unlock()
	jetzt := time.Now()
	offen, stunde := 0, 0
	for p, l := range swapAnfragen {
		var rest []swapAnfrage
		for _, a := range l {
			frisch := jetzt.Sub(a.seit) < time.Hour
			res := orderPartReserviert(a.order, a.swap)
			if !frisch && !res {
				continue
			}
			rest = append(rest, a)
			if p == peerID {
				if res {
					offen++
				}
				if frisch {
					stunde++
				}
			}
		}
		if len(rest) == 0 {
			delete(swapAnfragen, p)
		} else {
			swapAnfragen[p] = rest
		}
	}
	if offen >= swapOffenJeNode || stunde >= swapStundeJeNode {
		return false
	}
	swapAnfragen[peerID] = append(swapAnfragen[peerID], swapAnfrage{orderID, swapID, jetzt})
	return true
}
