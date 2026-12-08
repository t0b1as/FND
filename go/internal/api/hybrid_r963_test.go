package api

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fundus/node/internal/identity"
	"github.com/fundus/node/internal/messenger"
	"github.com/fundus/node/internal/storage"
	"go.uber.org/zap"
)

// fakeNetz verbindet Messenger im selben Prozess und merkt sich, was über die
// Leitung ging.
type fakeNetz struct {
	mu      sync.Mutex
	handler map[string]func([]byte)
	draht   [][]byte
}

func (f *fakeNetz) Publish(_ context.Context, topic string, data []byte) error {
	f.mu.Lock()
	h := f.handler[topic]
	f.draht = append(f.draht, append([]byte(nil), data...))
	f.mu.Unlock()
	if h != nil {
		h(data)
	}
	return nil
}
func (f *fakeNetz) SetTopicHandler(topic string, h func([]byte)) {
	f.mu.Lock()
	f.handler[topic] = h
	f.mu.Unlock()
}
func (f *fakeNetz) DeliverMessage(context.Context, string, string, []byte) bool { return false }

func TestMessengerHybridR963(t *testing.T) {
	anna, bert := testIdent(t, "about"), testIdent(t, "zoo")
	store, err := storage.New(t.TempDir(), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{store: store, log: zap.NewNop()}
	store.SetValidator(storage.RecordKeyDir, keydirPruefen)

	eintrag := func(id *identity.Identity, mitKEM bool) *storage.Record {
		fid, x := strings.ToLower(id.FundusID), id.X25519PublicKeyHex()
		sig, _ := id.Sign([]byte(fid + "|" + x))
		d := map[string]any{"fundus_id": fid, "x25519": x, "ed25519": id.PublicKeyHex, "sig": sig}
		if mitKEM {
			keydirKEMSetzen(d, id)
		}
		return &storage.Record{ID: "keydir:" + fid, Type: storage.RecordKeyDir, Data: d}
	}
	bfid, bx := strings.ToLower(bert.FundusID), bert.X25519PublicKeyHex()

	// 1. Verzeichnis: alter Eintrag ohne ML-KEM → klassisch
	if err := store.Put(eintrag(bert, false)); err != nil {
		t.Fatal(err)
	}
	if s.keydirKEM(bfid, bx) != "" {
		t.Fatal("ML-KEM-Schlüssel ohne Eintrag")
	}
	// neuer Eintrag mit ML-KEM
	if err := store.Put(eintrag(bert, true)); err != nil {
		t.Fatal(err)
	}
	kem := s.keydirKEM(bfid, bx)
	if kem == "" || kem != bert.MLKEMPublicKeyHex() || len(kem) != 2*identity.MLKEMPubBytes {
		t.Fatal("ML-KEM-Schlüssel fehlt im Verzeichnis")
	}
	// passt nur zum richtigen X25519-Schlüssel
	if s.keydirKEM(bfid, anna.X25519PublicKeyHex()) != "" {
		t.Fatal("ML-KEM-Schlüssel zu fremdem X25519-Schlüssel geliefert")
	}
	// Herabstufen: alte Fassung ohne ML-KEM trifft ein → Schlüssel bleibt
	if err := store.Put(eintrag(bert, false)); err != nil {
		t.Fatal(err)
	}
	if s.keydirKEM(bfid, bx) != kem {
		t.Fatal("ML-KEM-Schlüssel durch alte Fassung verloren")
	}
	// untergeschobener fremder ML-KEM-Schlüssel (Unterschrift passt nicht) → entfernt, alter bleibt
	falsch := eintrag(bert, false)
	falsch.Data["mlkem"], falsch.Data["ksig"] = anna.MLKEMPublicKeyHex(), recText(eintrag(bert, true), "ksig")
	if err := store.Put(falsch); err != nil {
		t.Fatal(err)
	}
	if s.keydirKEM(bfid, bx) != kem {
		t.Fatal("untergeschobener ML-KEM-Schlüssel angenommen")
	}
	// von Anna unterschriebener Schlüssel in Berts Eintrag
	falsch = eintrag(bert, false)
	asig, _ := anna.Sign(identity.KeydirKEMText(bfid, bx, anna.MLKEMPublicKeyHex()))
	falsch.Data["mlkem"], falsch.Data["ksig"] = anna.MLKEMPublicKeyHex(), asig
	_ = store.Put(falsch)
	if s.keydirKEM(bfid, bx) != kem {
		t.Fatal("fremd unterschriebener ML-KEM-Schlüssel angenommen")
	}

	// 2. Nachricht Anna → Bert: hybrid; Bert → Anna (kein Eintrag): klassisch
	netz := &fakeNetz{handler: map[string]func([]byte){}}
	ma, mb := messenger.New(anna, netz, zap.NewNop()), messenger.New(bert, netz, zap.NewNop())
	ma.SetKEMResolver(s.keydirKEM)
	mb.SetKEMResolver(s.keydirKEM)
	empfangen := make(chan string, 8)
	mb.OnMessage(func(m *messenger.Message, p *messenger.Payload) {
		if m.Type == messenger.TypeText {
			empfangen <- "bert:" + p.Text
		}
	})
	ma.OnMessage(func(m *messenger.Message, p *messenger.Payload) {
		if m.Type == messenger.TypeText {
			empfangen <- "anna:" + p.Text
		}
	})
	warte := func(soll string) {
		t.Helper()
		select {
		case g := <-empfangen:
			if g != soll {
				t.Fatalf("empfangen %q statt %q", g, soll)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("%q kam nicht an", soll)
		}
	}
	ctx := context.Background()
	m1, err := ma.Send(ctx, bert.FundusID, bx, "streng geheim")
	if err != nil {
		t.Fatal(err)
	}
	if len(m1.KEM) != 2*1088 {
		t.Fatalf("nicht hybrid verschlüsselt (kem %d Zeichen)", len(m1.KEM))
	}
	warte("bert:streng geheim")
	m2, err := mb.Send(ctx, anna.FundusID, anna.X25519PublicKeyHex(), "antwort")
	if err != nil {
		t.Fatal(err)
	}
	if m2.KEM != "" {
		t.Fatal("hybrid ohne Verzeichniseintrag")
	}
	warte("anna:antwort")

	// 3. Wer nur X25519 bricht, kann die hybride Nachricht nicht lesen: Der
	// Schlüssel allein aus dem ECDH-Geheimnis öffnet sie nicht.
	ecdh, _ := bert.ECDHSharedSecret(anna.X25519PublicKeyHex())
	roh, _ := hex.DecodeString(m1.EncryptedPayload)
	if _, err := identity.Decrypt(roh, ecdh); err == nil {
		t.Fatal("hybride Nachricht mit dem X25519-Geheimnis allein lesbar")
	}
	// Kapsel entfernt oder vertauscht → kommt nicht an
	for _, kaputt := range []func(m *messenger.Message){
		func(m *messenger.Message) { m.KEM = "" },
		func(m *messenger.Message) { m.KEM = strings.Repeat("ab", 1088) },
	} {
		m3, _ := ma.Send(ctx, bert.FundusID, bx, "echt")
		warte("bert:echt")
		if m3.KEM == "" {
			t.Fatal("nicht hybrid")
		}
		m3.ID = "x" + m3.ID
		kaputt(m3)
		raw, _ := json.Marshal(m3)
		mb.InjectIncoming(raw)
	}
	select {
	case g := <-empfangen:
		t.Fatalf("manipulierte Nachricht angenommen: %s", g)
	case <-time.After(1500 * time.Millisecond):
	}
}
