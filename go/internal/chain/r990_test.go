package chain

import (
	"bytes"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/ethereum/go-ethereum/crypto"
)

func r990Store(t testing.TB) (*boltStore, string) {
	dir := t.TempDir()
	st, err := OpenBlockStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := st.(*boltStore)
	s.db.NoSync = true
	t.Cleanup(func() { s.Close() })
	return s, dir
}

func r990Block(h uint64, marke byte) *Block {
	b := &Block{Header: BlockHeader{Height: h, Timestamp: h * 5, TxRoot: txRoot(nil)}}
	b.Header.Proposer[0] = marke
	a, q := make([]byte, 65), make([]byte, PQSigLen)
	_, _ = rand.Read(a)
	_, _ = rand.Read(q)
	b.Commit = [][]byte{a, q}
	return b
}

func TestSchlankAblegenR990(t *testing.T) {
	s, dir := r990Store(t)
	orig := map[uint64]*Block{}
	for h := uint64(1); h <= 3000; h++ {
		orig[h] = r990Block(h, 1)
		if err := s.Put(h, orig[h]); err != nil {
			t.Fatal(err)
		}
	}
	groesse := func() int64 { fi, _ := os.Stat(filepath.Join(dir, "chain.db")); return fi.Size() }
	for {
		n, err := s.schlankAblegen(100, 2500, 500)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			break
		}
	}
	pruefe := func(s *boltStore) {
		t.Helper()
		if s.schlankBis.Load() != 2500 {
			t.Fatalf("Stand %d", s.schlankBis.Load())
		}
		for h := uint64(1); h <= 3000; h++ {
			b, err := s.Get(h)
			if err != nil || b.Header.Hash() != orig[h].Header.Hash() || !bytes.Equal(b.Commit[0], orig[h].Commit[0]) {
				t.Fatalf("Block %d: %v", h, err)
			}
			voll := h < 100 || h > 2500
			if voll != (len(b.Commit) == 2) {
				t.Fatalf("Block %d: %d Unterschriften", h, len(b.Commit))
			}
		}
		if h, ok, _ := s.Highest(); !ok || h != 3000 {
			t.Fatal("höchster Block falsch: ", h)
		}
	}
	pruefe(s)
	// Der freie Platz nimmt neue Blöcke auf: Datei wächst kaum.
	vorher := groesse()
	for h := uint64(3001); h <= 5000; h++ {
		_ = s.Put(h, r990Block(h, 1))
	}
	if z := groesse() - vorher; z > 2<<20 {
		t.Fatalf("Datei wuchs um %d Bytes trotz freiem Platz", z)
	}
	// Neuer Ast mitten im schlanken Bereich: alles darüber gilt nicht mehr.
	neu := r990Block(2000, 7)
	if err := s.Put(2000, neu); err != nil {
		t.Fatal(err)
	}
	if b, _ := s.Get(2000); b.Header.Proposer[0] != 7 || len(b.Commit) != 2 {
		t.Fatal("alter Block statt neuem")
	}
	if ok, _ := s.Has(2001); ok {
		t.Fatal("Rest des alten Astes noch da")
	}
	if s.schlankBis.Load() != 1999 {
		t.Fatal("Stand nach Astwechsel: ", s.schlankBis.Load())
	}
	// Stand überlebt das Schließen.
	s.db.NoSync = false
	_ = s.db.Sync()
	s.Close()
	st, err := OpenBlockStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if st.(*boltStore).schlankBis.Load() != 1999 {
		t.Fatal("Stand nach Neustart verloren")
	}
}

// Das Validator-Set muss mit und ohne Zwischenspeicher dasselbe sein.
func TestFensterGleichR990(t *testing.T) {
	s, _ := r990Store(t)
	bc := &Blockchain{store: s, state: NewState()}
	for h := uint64(1); h <= 700; h++ {
		b := r990Block(h, byte(h*h/90%11+1))
		if h%37 == 0 {
			tx := &Transaction{Type: TxStake}
			tx.From[0] = byte(h % 200)
			tx.Fee = newZero()
			b.Transactions = []*Transaction{tx}
			b.Header.TxRoot = txRoot(b.Transactions)
			bc.state.getOrCreateStake(tx.From).Amount.Set(MinValidatorStake)
		}
		if err := bc.persistBlock(b); err != nil {
			t.Fatal(err)
		}
		bc.height, bc.head = h, &b.Header
		bc.deriveValidatorSetLocked()
		mit := bc.valSet.Hash()
		frisch := &Blockchain{store: s, state: bc.state, height: h}
		frisch.deriveValidatorSetLocked()
		if mit != frisch.valSet.Hash() {
			t.Fatalf("Höhe %d: Validator-Set weicht ab", h)
		}
		if len(bc.fenster) > int(ValidatorLookback) {
			t.Fatal("Zwischenspeicher wächst")
		}
		if h == 400 { // Ersatz eines Blocks im Fenster
			b2 := r990Block(h, 99)
			_ = bc.persistBlock(b2)
			bc.deriveValidatorSetLocked()
			f2 := &Blockchain{store: s, state: bc.state, height: h}
			f2.deriveValidatorSetLocked()
			if bc.valSet.Hash() != f2.valSet.Hash() {
				t.Fatal("ersetzter Block wirkt nicht")
			}
		}
	}
}

func TestArchivNodeR990(t *testing.T) {
	priv, _ := crypto.GenerateKey()
	bc := &Blockchain{proposer: PubkeyToAddress(&priv.PublicKey)}
	if bc.ArchivNode() {
		t.Fatal("gewöhnlicher Node gilt als Archiv")
	}
	t.Setenv("FUNDUS_CHAIN_ARCHIV", "1")
	if !bc.ArchivNode() {
		t.Fatal("Einstellung wirkt nicht")
	}
	t.Setenv("FUNDUS_CHAIN_ARCHIV", "0")
	bc.proposer = foundingAddrs()[0]
	if bc.ArchivNode() {
		t.Fatal("Abschalten beim Gründer wirkt nicht")
	}
	t.Setenv("FUNDUS_CHAIN_ARCHIV", "")
	if !bc.ArchivNode() {
		t.Fatal("Gründer muss Archiv sein")
	}
}

func BenchmarkSetNachBlockR990(b *testing.B) {
	s, _ := r990Store(b)
	bc := &Blockchain{store: s, state: NewState()}
	for h := uint64(1); h <= 300; h++ {
		_ = s.Put(h, r990Block(h, 1))
	}
	bc.height = 300
	b.Run("mit", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			delete(bc.fenster, 300)
			bc.deriveValidatorSetLocked()
		}
	})
	b.Run("ohne", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			bc.fenster = nil
			bc.deriveValidatorSetLocked()
		}
	})
}
