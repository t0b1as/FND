package api

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/fundus/node/internal/config"
	"github.com/fundus/node/internal/storage"
	"github.com/libp2p/go-libp2p/core/peer"
	"go.uber.org/zap"
)

type r991PayPal struct {
	antwort map[string]any
	code    int
	fragen  int
}

func (p *r991PayPal) RoundTrip(r *http.Request) (*http.Response, error) {
	code, v := 200, any(map[string]any{"access_token": "t", "expires_in": 3600})
	if !strings.Contains(r.URL.Path, "oauth2") {
		if r.Method != http.MethodGet {
			panic("Nachfrage darf nichts ändern")
		}
		p.fragen++
		code, v = p.code, p.antwort
	}
	b, _ := json.Marshal(v)
	return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
}

func TestPayPalNachschlagenR991(t *testing.T) {
	st, err := storage.New(t.TempDir(), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	node := &r990Node{id: peer.ID("verkaeufer"), proto: map[string]func(string, []byte) []byte{}}
	s := &Server{cfg: &config.Config{DataDir: t.TempDir()}, log: zap.NewNop(), store: st}
	s.node = node
	_ = os.WriteFile(s.hotspotDatei("hotspot-paypal.json"), []byte(`{"client_id":"id","secret":"geheim","modus":"live"}`), 0o600)
	verkaufMu.Lock()
	verkaufJePeer, verkaufUnbekannt = map[string]time.Time{}, nil
	verkaufMu.Unlock()
	verkaufWarteTakt = time.Millisecond
	alt := paypalClient.Transport
	defer func() { paypalClient.Transport = alt; verkaufWarteTakt = 5 * time.Second }()

	bestellung := func() map[string]any {
		return map[string]any{"status": "COMPLETED", "purchase_units": []any{map[string]any{
			"payee": map[string]any{"email_address": "ich@laden.de", "merchant_id": "ABCDEFGHJKLMN"},
			"items": []any{map[string]any{"sku": "x", "quantity": "2"}, map[string]any{"sku": "anderes", "quantity": "9"}},
			"payments": map[string]any{"captures": []any{map[string]any{"id": "ZAHL1", "status": "COMPLETED",
				"amount": map[string]any{"currency_code": "EUR", "value": "20.00"}}}},
		}}}
	}
	pu := func(b map[string]any) map[string]any { return b["purchase_units"].([]any)[0].(map[string]any) }
	d := map[string]any{"title": "x", "quantity": 5, "price_min": 10.0, "paypal": "ich@laden.de"}
	tx := paypalKaufKennung("ZAHL1", "x", "")

	faelle := []struct {
		name string
		tx   string
		n    int
		tun  func(map[string]any)
		gut  bool
	}{
		{"richtig", tx, 2, func(map[string]any) {}, true},
		{"nicht bezahlt", tx, 2, func(b map[string]any) { b["status"] = "APPROVED" }, false},
		{"mehr gemeldet als gekauft", tx, 3, func(map[string]any) {}, false},
		{"erfundene Kennung", "pp" + strings.Repeat("0", 40), 2, func(map[string]any) {}, false},
		{"anderer Empfänger", tx, 2, func(b map[string]any) {
			pu(b)["payee"] = map[string]any{"email_address": "fremd@x.de", "merchant_id": "ZZZZZZZZZZZZZ"}
		}, false},
		{"zurückgezahlt", tx, 2, func(b map[string]any) {
			pu(b)["payments"].(map[string]any)["captures"].([]any)[0].(map[string]any)["status"] = "REFUNDED"
		}, false},
		{"anderes Angebot", tx, 2, func(b map[string]any) { pu(b)["items"] = []any{map[string]any{"sku": "y", "quantity": "2"}} }, false},
	}
	for _, f := range faelle {
		b := bestellung()
		f.tun(b)
		err := paypalBestellungDeckt(b, f.tx, "x", f.n, d, "ich@laden.de")
		if (err == nil) != f.gut {
			t.Errorf("%s: %v", f.name, err)
		}
	}
	// Ausführung
	dv := map[string]any{"variants": []any{map[string]any{"name": "Rot", "price": 10.0}}}
	if len(variantenLesen(dv)) == 1 {
		if err := paypalBestellungDeckt(bestellung(), paypalKaufKennung("ZAHL1", "x", "Rot"), "x", 1, dv, "ich@laden.de"); err != nil {
			t.Error("Ausführung: ", err)
		}
	} else {
		t.Error("Testdaten für Ausführungen passen nicht")
	}

	// Ganzer Weg: fremder Node meldet, eigener Node fragt PayPal.
	if err := st.Put(&storage.Record{ID: "x", Type: storage.RecordListing, OwnerID: s.nodeID(), Data: d}); err != nil {
		t.Fatal(err)
	}
	bestand := func() int { r, _ := st.Get(storage.RecordListing, "x"); return listingQuantity(r.Data) }
	pp := &r991PayPal{antwort: bestellung(), code: 200}
	paypalClient.Transport = pp
	s.registerListingSoldProtocol()
	melden := func(best, tx string, n int) {
		raw, _ := json.Marshal(listingSoldMsg{ListingID: "x", Tx: tx, Quantity: n,
			PayPal: &mpVerkauf{Bestellung: best, ListingID: "x", Titel: "x", Anzahl: n, Modus: "live"}})
		node.proto[listingSoldProtocol]("fremd", raw)
	}
	warte := func(f func() bool) bool {
		for i := 0; i < 100; i++ {
			if f() {
				return true
			}
			time.Sleep(10 * time.Millisecond)
		}
		return false
	}
	melden("BEST1", tx, 2)
	if !warte(func() bool { return bestand() == 3 }) {
		t.Fatalf("bei PayPal bestätigter Verkauf nicht angerechnet: %d", bestand())
	}
	if !warte(func() bool { return len(s.mpVerkaeufe(0)) == 1 }) || s.mpVerkaeufe(0)[0].Ungeprueft {
		t.Fatalf("Verkauf falsch vermerkt: %+v", s.mpVerkaeufe(0))
	}
	pp.code, pp.antwort = 404, map[string]any{}
	melden("BEST2", "pp"+strings.Repeat("1", 40), 2)
	if !warte(func() bool { return len(s.mpVerkaeufe(0)) == 2 }) || !s.mpVerkaeufe(0)[1].Ungeprueft || bestand() != 3 {
		t.Fatalf("unbekannte Bestellung: %+v Bestand %d", s.mpVerkaeufe(0), bestand())
	}

	// Meldung kam nicht an: Der Kaufvermerk aus dem Abgleich genügt.
	pp.code, pp.antwort = 200, bestellung()
	pu(pp.antwort)["payments"].(map[string]any)["captures"].([]any)[0].(map[string]any)["id"] = "ZAHL2"
	tx2 := paypalKaufKennung("ZAHL2", "x", "")
	_ = st.PutSynced(&storage.Record{ID: "purchase-" + tx2, Type: storage.RecordPurchase, OwnerID: "fremd", UpdatedAt: time.Now(),
		Data: map[string]any{"listing_id": "x", "quantity": 1, "bestellung": "BEST3"}})
	if !warte(func() bool { invalidatePurchaseIndex(); pi := s.purchaseIndex()["x"]; return pi != nil && pi.txs[tx2] == 1 }) {
		t.Fatal("Kaufvermerk nicht bei PayPal bestätigt")
	}
	if pp.fragen > 8 {
		t.Fatal("zu viele Anfragen an PayPal: ", pp.fragen)
	}
}

func TestSwapDrosselR991(t *testing.T) {
	swapAnfragenMu.Lock()
	swapAnfragen = map[string][]swapAnfrage{}
	swapAnfragenMu.Unlock()
	erlaubt := 0
	for i := 0; i < 30; i++ {
		id := string(rune('a' + i))
		if swapAnfrageErlaubt("p", "o991", id) {
			reserveOrderPart("o991", id, 1, 1000)
			erlaubt++
		}
	}
	if erlaubt != swapOffenJeNode {
		t.Fatal("offene Anfragen: ", erlaubt)
	}
	if !swapAnfrageErlaubt("q", "o991", "zz") {
		t.Fatal("anderer Node mitgesperrt")
	}
	releaseOrderPart("o991", "a")
	if !swapAnfrageErlaubt("p", "o991", "neu") {
		t.Fatal("nach Abschluss weiter gesperrt")
	}
}
