package p2p

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/fundus/node/internal/chain"
	"github.com/libp2p/go-libp2p/core/peer"
)

// Nachladen im Paket zwischen zwei echten Nodes, Rückfall auf Einzelabruf und
// Verhalten bei einem Peer mit schlankem Altbestand.
func TestNachladenR990(t *testing.T) {
	a, b := r989Node(t), r989Node(t)
	if err := a.host.Connect(context.Background(), peer.AddrInfo{ID: b.host.ID(), Addrs: b.host.Network().ListenAddresses()}); err != nil {
		t.Fatal(err)
	}
	priv, _ := crypto.GenerateKey()
	from := chain.PubkeyToAddress(&priv.PublicKey)
	alt := chain.FoundingValidators
	chain.FoundingValidators = []string{from.Hex()}
	defer func() { chain.FoundingValidators = alt }()
	g, _ := chain.CanonicalGenesis(from)
	vs, _ := chain.NewValidatorSet([]chain.Address{from})
	neu := func() *chain.Blockchain {
		bc, err := chain.NewBlockchain(t.TempDir(), from, g, [32]byte{})
		if err != nil {
			t.Fatal(err)
		}
		bc.SetConsensus(vs, priv)
		t.Cleanup(func() { bc.Close() })
		return bc
	}
	quelle := neu()
	const anzahl = 450
	for i := uint64(1); i <= anzahl; i++ {
		if _, err := quelle.ProduceBlock(nil, chain.GenesisTimestamp+i*chain.BlockTime); err != nil {
			t.Fatal(err)
		}
	}
	b.mu.Lock()
	b.chain = quelle
	b.mu.Unlock()
	var anfragen atomic.Int64
	var altNode atomic.Bool
	var vollAb atomic.Uint64
	setzen := func(n *Node, bc *chain.Blockchain) { n.mu.Lock(); n.chain = bc; n.mu.Unlock() }
	b.RegisterProtocol(ChainSyncProtocol, func(_ string, data []byte) []byte {
		anfragen.Add(1)
		var q chainSyncRequest
		_ = json.Unmarshal(data, &q)
		if altNode.Load() && q.Kind == "blocks" {
			data, _ = json.Marshal(chainSyncRequest{Kind: "unbekannt"})
		}
		raw := b.handleChainSyncRequest(data)
		if v := vollAb.Load(); v > 0 {
			var r chainSyncResponse
			_ = json.Unmarshal(raw, &r)
			r.VollAb = v
			raw, _ = json.Marshal(r)
		}
		return raw
	})
	pid := b.host.ID().String()

	setzen(a, neu())
	start := time.Now()
	a.SyncChainFromPeer(pid)
	t.Logf("Paket: %d Blöcke, %d Anfragen, %v", a.chain.Height(), anfragen.Load(), time.Since(start))
	if a.chain.Height() != anzahl || anfragen.Load() > 6 {
		t.Fatalf("Höhe %d mit %d Anfragen", a.chain.Height(), anfragen.Load())
	}

	altNode.Store(true)
	setzen(a, neu())
	anfragen.Store(0)
	start = time.Now()
	a.SyncChainFromPeer(pid)
	t.Logf("einzeln: %d Blöcke, %d Anfragen, %v", a.chain.Height(), anfragen.Load(), time.Since(start))
	if a.chain.Height() != anzahl {
		t.Fatal("Rückfall auf Einzelabruf scheitert: ", a.chain.Height())
	}

	altNode.Store(false)
	vollAb.Store(100)
	setzen(a, neu())
	a.SyncChainFromPeer(pid)
	if a.chain.Height() != 0 {
		t.Fatal("Blöcke von schlankem Peer geladen")
	}
	if h, _ := a.MaxPeerHeight(time.Minute); h != anzahl {
		t.Fatal("Höhe des schlanken Peers zählt nicht: ", h)
	}
}
