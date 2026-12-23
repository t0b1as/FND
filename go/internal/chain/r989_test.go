package chain

import (
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/crypto"
)

func r989Chain(t *testing.T, n int) (*Blockchain, *Blockchain) {
	t.Helper()
	priv, _ := crypto.GenerateKey()
	from := PubkeyToAddress(&priv.PublicKey)
	var fc Address
	fc[0] = 0xAB
	allocs := []GenesisAccount{{Address: from, Balance: new(big.Int).Mul(big.NewInt(1000), big.NewInt(UFNDPerFND))}}
	st := NewState()
	st.Credit(from, allocs[0].Balance)
	g := &Block{Header: BlockHeader{Timestamp: GenesisTimestamp, FeeCollector: fc, TxRoot: txRoot(nil), StateRoot: st.Root()}, GenesisAllocs: allocs}
	alt := FoundingValidators
	FoundingValidators = []string{from.Hex()}
	t.Cleanup(func() { FoundingValidators = alt })
	vs, _ := NewValidatorSet([]Address{from})
	var out [2]*Blockchain
	for i := range out {
		bc, err := NewBlockchain(t.TempDir(), from, g, [32]byte{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { bc.Close() })
		bc.SetConsensus(vs, priv)
		out[i] = bc
	}
	for i := 1; i <= n; i++ {
		blk, err := out[0].ProduceBlock(nil, GenesisTimestamp+uint64(i)*BlockTime)
		if err != nil {
			t.Fatal(err)
		}
		if err := out[1].ImportBlock(blk); err != nil {
			t.Fatal(err)
		}
	}
	return out[0], out[1]
}

// Ein erfundener Block darf keinen Rückbau auslösen, ein echter schon.
func TestKonkurrenzblockR989(t *testing.T) {
	a, b := r989Chain(t, 5)
	// Echte Abzweigung: derselbe Vorgänger, anderer Zeitstempel, berechtigt signiert.
	eigen, _ := a.ProduceBlock(nil, GenesisTimestamp+6*BlockTime)
	fremd, err := b.ProduceBlock(nil, GenesisTimestamp+6*BlockTime+1)
	if err != nil {
		t.Fatal(err)
	}
	roh := func(blk *Block) []byte { r, _ := json.Marshal(blockToWire(blk)); return r }
	if eigen.Header.Hash() == fremd.Header.Hash() {
		t.Fatal("keine Abzweigung")
	}
	if err := a.PruefeKonkurrenzblock(roh(fremd), 5); err != nil {
		t.Fatal("echter Konkurrenzblock abgelehnt: ", err)
	}
	angreifer, _ := crypto.GenerateKey()
	aAdr := PubkeyToAddress(&angreifer.PublicKey)
	faelle := map[string]func(*Block){
		"ohne Unterschrift":             func(x *Block) { x.Commit = nil },
		"fremder Schlüssel, alter Name": func(x *Block) { _ = SignBlock(x, angreifer) },
		"fremder Schlüssel, eigener Name": func(x *Block) {
			x.Header.Proposer = aAdr
			_ = SignBlock(x, angreifer)
		},
		"Kopf nachträglich geändert": func(x *Block) { x.Header.Round = 0; x.Header.Timestamp++ },
		"anderer Vorgänger":          func(x *Block) { x.Header.PrevHash[0] ^= 1 },
	}
	for name, f := range faelle {
		x := *fremd
		x.Commit = append([][]byte(nil), fremd.Commit...)
		f(&x)
		if a.PruefeKonkurrenzblock(roh(&x), 5) == nil {
			t.Errorf("%s: angenommen", name)
		}
	}
	if a.PruefeKonkurrenzblock(roh(fremd), 3) == nil {
		t.Error("falsche Höhe angenommen")
	}
	if err := a.RueckbauErlaubt(5); err != nil {
		t.Error(err)
	}
}

// kaputterSpeicher lässt das Ablegen eines Blocks scheitern (Datenträger voll).
type kaputterSpeicher struct {
	BlockStore
	kaputt bool
}

func (k *kaputterSpeicher) Put(h uint64, b *Block) error {
	if k.kaputt {
		return errors.New("kein Platz")
	}
	return k.BlockStore.Put(h, b)
}

// Nach einem gescheiterten Block muss die Chain ohne Neustart weiterlaufen.
func TestZustandNachFehlerR989(t *testing.T) {
	a, b := r989Chain(t, 3)
	ziel := Address{7}
	tx, err := BuildSignedTransfer(a.signKey, ziel, big.NewInt(UFNDPerFND), 0)
	if err != nil {
		t.Fatal(err)
	}
	blk, err := a.ProduceBlock([]*Transaction{tx}, GenesisTimestamp+4*BlockTime)
	if err != nil {
		t.Fatal(err)
	}
	sp := &kaputterSpeicher{BlockStore: b.store, kaputt: true}
	b.store = sp
	if err := b.ImportBlock(blk); err == nil || !strings.Contains(err.Error(), "kein Platz") {
		t.Fatal("Fehler erwartet: ", err)
	}
	sp.kaputt = false
	if b.Balance(ziel) != "0" || b.Height() != 3 {
		t.Fatalf("Zustand nicht zurückgesetzt: %s, Höhe %d", b.Balance(ziel), b.Height())
	}
	// Falscher state_root, aber gültig unterschrieben.
	x := *blk
	x.Header.StateRoot[0] ^= 1
	_ = SignBlock(&x, a.signKey)
	if b.ImportBlock(&x) == nil {
		t.Fatal("falscher state_root angenommen")
	}
	if err := b.ImportBlock(blk); err != nil {
		t.Fatal("Chain hängt nach gescheitertem Block: ", err)
	}
	if b.Balance(ziel) == "0" {
		t.Fatal("Überweisung fehlt")
	}
}

// Eine SOL-Gutschrift in den Blöcken seit dem letzten Abbild darf den Start
// nicht verhindern.
func TestBrueckeBeimStartR989(t *testing.T) {
	a, _ := r989Chain(t, 2)
	bruecke := PubkeyToAddress(&a.signKey.PublicKey)
	a.SetBridgeAuthority(bruecke)
	p := &SolCreditPayload{Recipient: Address{9}, UFND: 5, SolTxSig: "sig1"}
	roh, _ := p.Encode()
	tx, err := BuildSignedTx(a.signKey, TxSolCredit, nil, roh, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ProduceBlock([]*Transaction{tx}, GenesisTimestamp+3*BlockTime); err != nil {
		t.Fatal(err)
	}
	g, _ := a.loadBlock(0)
	dir, eigner := a.dir, a.proposer
	a.Close()
	os.RemoveAll(snapDir(dir)) // R992: das Abbild vom Beenden machte das Nachrechnen überflüssig
	defer func() { StartBruecke = Address{} }()
	if _, err := NewBlockchain(dir, eigner, g, [32]byte{}); err == nil {
		t.Fatal("Gegenprobe: ohne Brücken-Adresse sollte das Laden scheitern")
	}
	StartBruecke = bruecke
	bc, err := NewBlockchain(dir, eigner, g, [32]byte{})
	if err != nil {
		t.Fatal(err)
	}
	defer bc.Close()
	if bc.Balance(Address{9}) != "5" {
		t.Fatal("Gutschrift fehlt")
	}
}
