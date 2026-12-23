package p2p

import (
	"context"
	"crypto/ecdsa"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/fundus/node/internal/chain"
	"github.com/libp2p/go-libp2p/core/peer"
)

// Nachgestellt: Validator 0 war lange abgeschnitten und baute allein, 1 und 2
// bauten gemeinsam weiter. Wessen erster Block „besser“ ist, darf nichts ändern:
// 0 wechselt, 1 bleibt.
func TestAbgeschnittenerWechseltR996(t *testing.T) {
	var priv [3]*ecdsa.PrivateKey
	var adr []chain.Address
	var hex []string
	for i := range priv {
		priv[i], _ = crypto.GenerateKey()
		adr = append(adr, chain.PubkeyToAddress(&priv[i].PublicKey))
		hex = append(hex, adr[i].Hex())
	}
	alt := chain.FoundingValidators
	chain.FoundingValidators = hex
	defer func() { chain.FoundingValidators = alt }()
	g, _ := chain.CanonicalGenesis(adr[0])
	var bc [3]*chain.Blockchain
	for i := range bc {
		c, err := chain.NewBlockchain(t.TempDir(), adr[i], g, [32]byte{})
		if err != nil {
			t.Fatal(err)
		}
		vs, _ := chain.NewValidatorSet(adr)
		c.SetConsensus(vs, priv[i])
		t.Cleanup(func() { c.Close() })
		bc[i] = c
	}
	ts := uint64(time.Now().Unix()) - 200*20 - 100
	bau := func(n int, gruppe ...int) {
		t.Helper()
		zeit := ts
		for k := 0; k < n; k++ {
			zeit += 20
			fertig := false
			for runde := uint64(0); runde < 3 && !fertig; runde++ {
				for _, i := range gruppe {
					blk, err := bc[i].ProduceBlockRound(nil, zeit, runde)
					if err != nil {
						continue
					}
					for _, j := range gruppe {
						if j != i {
							if err := bc[j].ImportBlock(blk); err != nil {
								t.Fatal(err)
							}
						}
					}
					fertig = true
					break
				}
			}
			if !fertig {
				t.Fatal("niemand dran")
			}
		}
		if len(gruppe) == 3 {
			ts = zeit
		}
	}
	bau(5, 0, 1, 2)
	bau(70, 0)
	bau(190, 1, 2)

	knoten := []*Node{r989Node(t), r989Node(t)}
	k0, k1 := knoten[0], knoten[1]
	if err := k0.host.Connect(context.Background(), peer.AddrInfo{ID: k1.host.ID(), Addrs: k1.host.Network().ListenAddresses()}); err != nil {
		t.Fatal(err)
	}
	for i, k := range knoten {
		c := bc[i]
		k.mu.Lock()
		k.chain = c
		k.mu.Unlock()
		kk := k
		k.RegisterProtocol(ChainSyncProtocol, func(_ string, d []byte) []byte { return kk.handleChainSyncRequest(d) })
	}
	wechsel := make(chan uint64, 1)
	SetForkLoseHandler(func(_ string, v uint64) { wechsel <- v })
	defer SetForkLoseHandler(nil)
	lauf := func(k *Node, c *chain.Blockchain, wer *Node, h uint64) (uint64, bool) {
		forkMu.Lock()
		forkLastPeer, forkLastSwitch = map[string]time.Time{}, time.Time{}
		forkMu.Unlock()
		k.resolveFork(wer.host.ID().String(), c, h)
		select {
		case v := <-wechsel:
			return v, true
		default:
			return 0, false
		}
	}
	if v, w := lauf(k1, bc[1], k0, bc[0].Height()); w {
		t.Fatalf("Die Mehrheit gibt ihren Ast auf (Vorfahr %d)", v)
	}
	if v, w := lauf(k0, bc[0], k1, bc[1].Height()); !w || v != 5 {
		t.Fatalf("Der Abgeschnittene wechselt nicht (%d, %v)", v, w)
	}
	if n := len(bc[0].TransaktionenAb(5)); n != 0 {
		t.Fatal(n)
	}

	// Belege, die nichts beweisen dürfen.
	beleg := func(c *chain.Blockchain, von, bis uint64) (l [][]byte) {
		for h := von; h <= bis; h++ {
			b, _ := c.ExportBlockJSON(h)
			l = append(l, b)
		}
		return
	}
	hoch := bc[1].Height()
	gut := beleg(bc[1], hoch-59, hoch)
	if err := bc[0].FremderAstGetragen(gut, 5); err != nil {
		t.Fatal(err)
	}
	if bc[0].FremderAstGetragen(gut[1:], 5) == nil {
		t.Error("zu kurzer Beleg gilt")
	}
	luecke := append(append([][]byte{}, gut[:30]...), gut[31:]...)
	luecke = append(beleg(bc[1], hoch-60, hoch-60), luecke...)
	if bc[0].FremderAstGetragen(luecke, 5) == nil {
		t.Error("Beleg mit Lücke gilt")
	}
	if bc[1].FremderAstGetragen(beleg(bc[0], bc[0].Height()-59, bc[0].Height()), 5) == nil {
		t.Error("Ast eines Einzelnen gilt als Mehrheit")
	}
	if bc[0].FremderAstGetragen(beleg(bc[1], 20, 79), 5) == nil {
		t.Error("veralteter Beleg gilt")
	}
}
