package chain

import (
	"math/big"
	"os"
	"testing"
	"time"
)

// Tiefer Rückbau ohne brauchbares Abbild: der Neuaufbau ab Block 1 muss
// dasselbe ergeben und die Abbilder des verworfenen Asts müssen weg sein.
func TestNeuaufbauR993(t *testing.T) {
	bc, _ := r989Chain(t, 60)
	blk, err := bc.loadBlock(40)
	if err != nil {
		t.Fatal(err)
	}
	soll := blk.Header.StateRoot
	g, _ := bc.loadBlock(0)
	dir := bc.dir
	if err := bc.RewindTo(40); err != nil {
		t.Fatal(err)
	}
	bc.store.Close()
	if err := os.MkdirAll(snapDir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, h := range []uint64{2000, 4000, 6000} { // verworfener Ast
		if err := os.WriteFile(snapPath(dir, h), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	neu, err := NewBlockchain(dir, Address{}, g, [32]byte{})
	if err != nil {
		t.Fatal(err)
	}
	defer neu.Close()
	if neu.height != 40 || neu.state.Root() != soll {
		t.Fatal("falscher Stand", neu.height)
	}
	if l, _ := os.ReadDir(snapDir(dir)); len(l) != 0 {
		t.Fatal("Abbilder des verworfenen Asts liegen noch: ", len(l))
	}
}

// Ein verfälschter Zustand fällt trotz ausgelassener Zwischenprüfung auf.
func TestNachrechnenFindetFehlerR993(t *testing.T) {
	a, _ := r989Chain(t, 5)
	st := NewState()
	g, _ := a.loadBlock(0)
	for _, x := range g.GenesisAllocs {
		st.Credit(x.Address, x.Balance)
	}
	st.Credit(Address{3}, big.NewInt(1)) // Abweichung ganz am Anfang
	kopf := &g.Header
	for h := uint64(1); h <= 5; h++ {
		blk, _ := a.loadBlock(h)
		err := blockNachrechnen(kopf, blk, st, a.feeCollector, h == 5)
		if (err != nil) != (h == 5) {
			t.Fatal(h, err)
		}
		kopf = &blk.Header
	}
}

func TestNeuaufbauDauerR993(t *testing.T) {
	if os.Getenv("DAUER") == "" {
		t.Skip()
	}
	a, _ := r989Chain(t, 20000)
	g, _ := a.loadBlock(0)
	for _, wurzel := range []bool{true, false} {
		st := NewState()
		for _, x := range g.GenesisAllocs {
			st.Credit(x.Address, x.Balance)
		}
		for i := 0; i < 1500; i++ {
			e := &Escrow{Amount: big.NewInt(5), Premium: new(big.Int)}
			e.ID[0], e.ID[1] = byte(i), byte(i>>8)
			st.escrows[e.ID] = e
		}
		t0 := time.Now()
		kopf := &g.Header
		for h := uint64(1); h <= 20000; h++ {
			blk, err := a.loadBlock(h)
			if err != nil {
				t.Fatal(err)
			}
			if wurzel {
				st.Root()
			}
			if err := blockNachrechnen(kopf, blk, st, a.feeCollector, false); err != nil {
				t.Fatal(err)
			}
			kopf = &blk.Header
		}
		t.Log("Wurzel je Block:", wurzel, "→ 20.000 Blöcke in", time.Since(t0))
	}
}
