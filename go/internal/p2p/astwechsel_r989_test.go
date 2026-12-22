package p2p

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/fundus/node/internal/chain"
	"github.com/fundus/node/internal/config"
	"github.com/fundus/node/internal/storage"
	"github.com/libp2p/go-libp2p/core/peer"
	"go.uber.org/zap"
)

func r989Node(t *testing.T) *Node {
	t.Helper()
	dir := t.TempDir()
	st, err := storage.New(dir, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	ctx, abbr := context.WithCancel(context.Background())
	n, err := NewNode(ctx, &config.Config{DataDir: dir, P2PHost: "127.0.0.1", P2PReachability: "private"}, st, zap.NewNop())
	if err != nil {
		abbr()
		t.Fatal(err)
	}
	t.Cleanup(func() { abbr(); _ = n.host.Close(); st.Close() })
	return n
}

// Ein Node ohne Stake legt einen erfundenen Block vor: Der angegriffene Node
// darf seine Chain nicht zurückbauen. Zwei echte libp2p-Nodes über TCP.
func TestErfundenerAstR989(t *testing.T) {
	a, b := r989Node(t), r989Node(t)
	ctx := context.Background()
	if err := a.host.Connect(ctx, peer.AddrInfo{ID: b.host.ID(), Addrs: b.host.Network().ListenAddresses()}); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	a.peers[b.host.ID()] = time.Now()
	a.mu.Unlock()
	if a.PeerCount() != 1 {
		t.Fatal("verbundener Peer fehlt")
	}

	priv, _ := crypto.GenerateKey()
	from := chain.PubkeyToAddress(&priv.PublicKey)
	alt := chain.FoundingValidators
	chain.FoundingValidators = []string{from.Hex()}
	defer func() { chain.FoundingValidators = alt }()
	g, _ := chain.CanonicalGenesis(from)
	vs, _ := chain.NewValidatorSet([]chain.Address{from})
	neueChain := func() *chain.Blockchain {
		bc, err := chain.NewBlockchain(t.TempDir(), from, g, [32]byte{})
		if err != nil {
			t.Fatal(err)
		}
		bc.SetConsensus(vs, priv)
		t.Cleanup(func() { bc.Close() })
		return bc
	}
	bcA, bcB := neueChain(), neueChain()
	for i := uint64(1); i <= 6; i++ {
		blk, err := bcA.ProduceBlock(nil, chain.GenesisTimestamp+i*chain.BlockTime)
		if err != nil {
			t.Fatal(err)
		}
		if i <= 3 {
			_ = bcB.ImportBlock(blk)
		}
	}
	a.mu.Lock()
	a.chain = bcA
	a.mu.Unlock()

	gewechselt := make(chan uint64, 1)
	SetForkLoseHandler(func(_ string, vorfahr uint64) { gewechselt <- vorfahr })
	defer SetForkLoseHandler(nil)

	// b antwortet: bis Block 3 wahrheitsgetreu, danach mit dem, was erfinden liefert.
	antworten := func(erfinden func(h uint64) []byte) {
		b.RegisterProtocol(ChainSyncProtocol, func(_ string, data []byte) []byte {
			var q chainSyncRequest
			_ = json.Unmarshal(data, &q)
			gh := bcA.GenesisHeaderHash()
			r := chainSyncResponse{Genesis: fmt.Sprintf("%x", gh), Height: 6}
			if q.Kind == "block" {
				if q.Height <= 3 {
					r.Block, _ = bcA.ExportBlockJSON(q.Height)
				} else {
					r.Block = erfinden(q.Height)
				}
			}
			out, _ := json.Marshal(r)
			return out
		})
	}
	lauf := func() (uint64, bool) {
		forkMu.Lock()
		forkLastPeer, forkLastSwitch = map[string]time.Time{}, time.Time{}
		forkMu.Unlock()
		a.resolveFork(b.host.ID().String(), bcA, 6)
		select {
		case v := <-gewechselt:
			return v, true
		case <-time.After(50 * time.Millisecond):
			return 0, false
		}
	}

	// 1) Echte Blöcke mit verändertem Zeitstempel und unpassender Unterschrift –
	// so oft variiert, bis der Hash kleiner ist als unserer (gewinnt die Regel).
	unser, _ := bcA.BlockHashAt(4)
	antworten(func(h uint64) []byte {
		roh, _ := bcA.ExportBlockJSON(h)
		var m map[string]any
		dec := json.NewDecoder(bytes.NewReader(roh))
		dec.UseNumber()
		_ = dec.Decode(&m)
		kopf := m
		if x, ok := m["header"].(map[string]any); ok {
			kopf = x
		}
		ts, _ := new(big.Int).SetString(fmt.Sprint(kopf["timestamp"]), 10)
		for i := 0; i < 200; i++ {
			ts.Add(ts, big.NewInt(1))
			kopf["timestamp"] = json.Number(ts.String())
			neu, _ := json.Marshal(m)
			if hash, _, err := bcA.HashOfBlockJSON(neu); err == nil && string(hash[:]) < string(unser[:]) {
				return neu
			}
		}
		return roh
	})
	if v, w := lauf(); w {
		t.Fatalf("Rückbau auf %d durch erfundenen Block ausgelöst", v)
	}

	// 2) Gegenprobe: ein echter, berechtigt unterschriebener Ast mit kleinerem
	// Hash löst den Wechsel weiterhin aus.
	for v := uint64(1); ; v++ {
		if v > 60 {
			t.Skip("kein kleinerer Hash gefunden")
		}
		probe := neueChain()
		for i := uint64(1); i <= 3; i++ {
			r, _ := bcA.ExportBlockJSON(i)
			if err := probe.ImportBlockJSON(r); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := probe.ProduceBlock(nil, chain.GenesisTimestamp+4*chain.BlockTime+v); err != nil {
			t.Fatal(err)
		}
		if h, _ := probe.BlockHashAt(4); string(h[:]) >= string(unser[:]) {
			continue
		}
		for i := uint64(5); i <= 6; i++ {
			_, _ = probe.ProduceBlock(nil, chain.GenesisTimestamp+i*chain.BlockTime+100)
		}
		antworten(func(h uint64) []byte { r, _ := probe.ExportBlockJSON(h); return r })
		break
	}
	if v, w := lauf(); !w || v != 3 {
		t.Fatalf("echter Astwechsel blieb aus (%d, %v)", v, w)
	}

	// 3) Getrennte Peers zählen nicht mehr als verbunden.
	_ = a.host.Network().ClosePeer(b.host.ID())
	for i := 0; i < 50 && a.PeerCount() > 0; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if a.PeerCount() != 0 {
		t.Fatal("getrennter Peer gilt noch als verbunden")
	}
}
