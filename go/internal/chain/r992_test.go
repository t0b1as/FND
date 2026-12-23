package chain

import (
	"os"
	"reflect"
	"testing"
)

// Beim Beenden abgelegter Zustand: Der nächste Start rechnet nichts nach.
func TestAbbildBeimBeendenR992(t *testing.T) {
	bc, _ := r989Chain(t, 37)
	dir, wurzel, kopf := bc.dir, bc.state.Root(), bc.head.Hash()
	g, err := bc.loadBlock(0)
	if err != nil {
		t.Fatal(err)
	}
	if err := bc.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(snapPath(dir, 37)); err != nil {
		t.Fatal("kein Abbild: ", err)
	}
	neu, err := NewBlockchain(dir, Address{}, g, [32]byte{})
	if err != nil {
		t.Fatal(err)
	}
	defer neu.Close()
	if neu.state.Root() != wurzel || neu.head.Hash() != kopf {
		t.Fatal("anderer Zustand")
	}
	if neu.snapInfo != "Abbild bei Höhe 37, nur 0 Blöcke nachgerechnet" {
		t.Fatal(neu.snapInfo)
	}
}

func TestAbbilderBehaltenR992(t *testing.T) {
	var liegt []uint64
	for h := uint64(2000); h <= 60000; h += 2000 {
		liegt = append(liegt, h)
		weg := map[uint64]bool{}
		for _, w := range abbilderEntbehrlich(append([]uint64(nil), liegt...)) {
			weg[w] = true
		}
		var rest []uint64
		for _, x := range liegt {
			if !weg[x] {
				rest = append(rest, x)
			}
		}
		liegt = rest
	}
	if !reflect.DeepEqual(liegt, []uint64{40000, 50000, 56000, 58000, 60000}) {
		t.Fatal(liegt)
	}
	if w := abbilderEntbehrlich([]uint64{60000, 60123, 60777}); !reflect.DeepEqual(w, []uint64{60123}) {
		t.Fatal(w)
	}
}

// Der Zwischenstand der Wurzeln darf nie einen alten Wert liefern.
func TestMengenStandR992(t *testing.T) {
	s := NewState()
	for i := byte(0); i < 5; i++ {
		s.Root()
		s.redeemedReceipts[[32]byte{i}] = true
		s.redeemedSolTxs[[32]byte{i, 1}] = true
		f := NewState()
		for k := range s.redeemedReceipts {
			f.redeemedReceipts[k] = true
		}
		for k := range s.redeemedSolTxs {
			f.redeemedSolTxs[k] = true
		}
		if s.Root() != f.Root() || s.Root() != f.Root() {
			t.Fatal("veraltete Wurzel bei ", i)
		}
	}
}
