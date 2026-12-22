package api

import (
	"encoding/hex"
	"encoding/json"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/fundus/node/internal/chain"
	"github.com/fundus/node/internal/config"
	"github.com/fundus/node/internal/p2p"
	"github.com/fundus/node/internal/storage"
	"github.com/libp2p/go-libp2p/core/peer"
	"go.uber.org/zap"
)

type r990Node struct {
	p2p.P2PNode
	id    peer.ID
	heim  map[string]bool
	proto map[string]func(string, []byte) []byte
}

func (n *r990Node) ID() peer.ID                                              { return n.id }
func (n *r990Node) Peers() []peer.ID                                         { return nil }
func (n *r990Node) SignData(b []byte) ([]byte, error)                        { return []byte("sig"), nil }
func (n *r990Node) PeerImHeimnetz(p string) bool                             { return n.heim[p] }
func (n *r990Node) RegisterProtocol(p string, h func(string, []byte) []byte) { n.proto[p] = h }

func TestVerkaufsmeldungR990(t *testing.T) {
	st, err := storage.New(t.TempDir(), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	node := &r990Node{id: peer.ID("verkaeufer"), heim: map[string]bool{"heim": true}, proto: map[string]func(string, []byte) []byte{}}
	s := &Server{cfg: &config.Config{DataDir: t.TempDir()}, log: zap.NewNop(), store: st}
	s.node = node

	// Chain mit einer echten Hinterlegung über 2 × 10 FND.
	priv, _ := crypto.GenerateKey()
	kaeufer := chain.PubkeyToAddress(&priv.PublicKey)
	alt := chain.FoundingValidators
	chain.FoundingValidators = []string{kaeufer.Hex()}
	defer func() { chain.FoundingValidators = alt }()
	g, _ := chain.CanonicalGenesis(kaeufer)
	bc, err := chain.NewBlockchain(t.TempDir(), kaeufer, g, [32]byte{})
	if err != nil {
		t.Fatal(err)
	}
	defer bc.Close()
	vs, _ := chain.NewValidatorSet([]chain.Address{kaeufer})
	bc.SetConsensus(vs, priv)
	s.chain = bc

	inhalt := [32]byte{1, 2, 3}
	angebot := func(id string, h [32]byte) {
		if err := st.Put(&storage.Record{ID: id, Type: storage.RecordListing, OwnerID: s.nodeID(), CreatedAt: time.Now(), UpdatedAt: time.Now(),
			Data: map[string]any{"title": id, "quantity": 5, "price_min": 10.0, "content_hash": "0x" + hex.EncodeToString(h[:])}}); err != nil {
			t.Fatal(err)
		}
	}
	angebot("a", inhalt)
	angebot("b", [32]byte{9})
	bestand := func(id string) int {
		r, _ := st.Get(storage.RecordListing, id)
		return listingQuantity(r.Data)
	}
	betrag := new(big.Int).Mul(big.NewInt(20), big.NewInt(chain.UFNDPerFND))
	oeffnen := func(summe *big.Int, nonce uint64) string {
		p := (&chain.EscrowOpenPayload{Seller: chain.Address{5}, Amount: summe, Deadline: 1000, ContentHash: inhalt}).Encode()
		tx, err := chain.BuildSignedTx(priv, chain.TxEscrowOpen, chain.FeeForValue(summe), p, nonce)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := bc.ProduceBlock([]*chain.Transaction{tx}, chain.GenesisTimestamp+(nonce+1)*chain.BlockTime); err != nil {
			t.Fatal(err)
		}
		h := tx.Hash()
		return "0x" + hex.EncodeToString(h[:])
	}
	verkaufMu.Lock()
	verkaufJePeer, verkaufUnbekannt = map[string]time.Time{}, nil
	verkaufMu.Unlock()
	verkaufWarteTakt = time.Millisecond
	defer func() { verkaufWarteTakt = 5 * time.Second }()
	s.registerListingSoldProtocol()
	melden := func(von string, m listingSoldMsg) bool {
		raw, _ := json.Marshal(m)
		return string(node.proto[listingSoldProtocol](von, raw)) == `{"ok":true}`
	}

	// Erfundene Käufe ändern nichts.
	melden("fremd", listingSoldMsg{ListingID: "a", Tx: "0xabc", Quantity: 5})
	melden("fremd", listingSoldMsg{ListingID: "a", Tx: "0x" + hex.EncodeToString(make([]byte, 32)), Quantity: 5})
	time.Sleep(60 * time.Millisecond)
	if bestand("a") != 5 {
		t.Fatal("erfundener FND-Kauf verändert den Bestand")
	}
	// Echter Kauf: gilt, aber nur für dieses Angebot, nur gedeckt, nur einmal.
	echt := oeffnen(betrag, 0)
	melden("fremd", listingSoldMsg{ListingID: "b", Tx: echt, Quantity: 2})
	time.Sleep(60 * time.Millisecond)
	if bestand("b") != 5 {
		t.Fatal("Kauf eines anderen Angebots angerechnet")
	}
	for i := 0; i < 2; i++ {
		if !melden("fremd", listingSoldMsg{ListingID: "a", Tx: echt, Quantity: 2}) {
			t.Fatal("echter Kauf abgelehnt")
		}
	}
	if bestand("a") != 3 {
		t.Fatalf("Bestand nach echtem Kauf: %d", bestand("a"))
	}
	pfennig := oeffnen(big.NewInt(chain.UFNDPerFND/10), 1)
	melden("fremd", listingSoldMsg{ListingID: "a", Tx: pfennig, Quantity: 3})
	time.Sleep(60 * time.Millisecond)
	if bestand("a") != 3 {
		t.Fatal("0,1 FND kaufen den ganzen Bestand")
	}
	// Meldung trifft vor dem Block ein.
	p := (&chain.EscrowOpenPayload{Seller: chain.Address{5}, Amount: betrag, Deadline: 1000, ContentHash: inhalt}).Encode()
	tx, _ := chain.BuildSignedTx(priv, chain.TxEscrowOpen, chain.FeeForValue(betrag), p, 2)
	h := tx.Hash()
	verkaufWarteTakt = 20 * time.Millisecond
	melden("fremd", listingSoldMsg{ListingID: "a", Tx: hex.EncodeToString(h[:]), Quantity: 1})
	if _, err := bc.ProduceBlock([]*chain.Transaction{tx}, chain.GenesisTimestamp+3*chain.BlockTime); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50 && bestand("a") != 2; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if bestand("a") != 2 {
		t.Fatalf("Kauf aus dem nächsten Block nicht angerechnet: %d", bestand("a"))
	}

	// PayPal: unbekannter Node → nur vermerkt; Heimnetz und Verbundschlüssel → gilt.
	pp := func(best string) *mpVerkauf {
		return &mpVerkauf{Bestellung: best, ListingID: "b", Titel: "b", Anzahl: 1, Modus: "live"}
	}
	melden("fremd", listingSoldMsg{ListingID: "b", Tx: "pp01", Quantity: 1, PayPal: pp("B1")})
	if bestand("b") != 5 {
		t.Fatal("PayPal-Meldung eines unbekannten Nodes verändert den Bestand")
	}
	bisVerkaeufe := func(n int) []mpVerkauf {
		for i := 0; i < 100 && len(s.mpVerkaeufe(0)) < n; i++ {
			time.Sleep(10 * time.Millisecond)
		}
		return s.mpVerkaeufe(0)
	}
	if l := bisVerkaeufe(1); len(l) != 1 || !l[0].Ungeprueft || l[0].Grund == "" {
		t.Fatalf("Hinweis fehlt: %+v", l)
	}
	melden("fremd", listingSoldMsg{ListingID: "b", Tx: "pp02", Quantity: 1, PayPal: pp("B2")})
	time.Sleep(100 * time.Millisecond)
	if len(s.mpVerkaeufe(0)) != 1 {
		t.Fatal("Drosselung greift nicht")
	}
	melden("heim", listingSoldMsg{ListingID: "b", Tx: "pp03", Quantity: 1, PayPal: pp("B3")})
	if bestand("b") != 4 {
		t.Fatal("PayPal-Meldung aus dem Heimnetz abgelehnt")
	}
	t.Setenv("FUNDUS_CLUSTER_KEY", "geheim")
	n := s.verkaufNachweis("pp04", "b", 1)
	melden("fern", listingSoldMsg{ListingID: "b", Tx: "pp04", Quantity: 2, PayPal: pp("B4"), Nachweis: n}) // andere Menge
	if bestand("b") != 4 {
		t.Fatal("Nachweis für andere Menge angenommen")
	}
	melden("fern", listingSoldMsg{ListingID: "b", Tx: "pp04", Quantity: 1, PayPal: pp("B4"), Nachweis: n})
	if bestand("b") != 3 {
		t.Fatal("Verbund-Nachweis abgelehnt")
	}

	// Kaufvermerke aus dem Abgleich: erfundene zählen nicht, eigene schon.
	vermerk := func(tx, owner string) {
		_ = st.PutSynced(&storage.Record{ID: "purchase-" + tx, Type: storage.RecordPurchase, OwnerID: owner, UpdatedAt: time.Now(),
			Data: map[string]any{"listing_id": "b", "quantity": 3}})
	}
	vermerk("pp77", s.nodeID()) // behauptet, von uns zu sein, ohne Unterschrift
	vermerk(hex.EncodeToString(make([]byte, 32)), "")
	invalidatePurchaseIndex()
	if pi := s.purchaseIndex()["b"]; pi != nil {
		t.Fatalf("erfundene Vermerke zählen: %+v", pi)
	}
	s.kaufVermerkSpeichern("pp88", "b", 1, map[string]any{"listing_id": "b", "quantity": 1})
	if pi := s.purchaseIndex()["b"]; pi == nil || pi.qty != 1 {
		t.Fatalf("eigener Kauf zählt nicht: %+v", pi)
	}
}
