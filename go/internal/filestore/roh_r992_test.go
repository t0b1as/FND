package filestore

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"runtime"
	"testing"
	"time"

	"github.com/fundus/node/internal/config"
	"github.com/fundus/node/internal/p2p"
	"github.com/fundus/node/internal/storage"
	"go.uber.org/zap"
)

func r992Node(t *testing.T) *p2p.Node {
	dir := t.TempDir()
	st, err := storage.New(dir, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	ctx, abbr := context.WithCancel(context.Background())
	n, err := p2p.NewNode(ctx, &config.Config{DataDir: dir, P2PHost: "0.0.0.0", P2PReachability: "private"}, st, zap.NewNop())
	if err != nil {
		abbr()
		t.Fatal(err)
	}
	t.Cleanup(func() { abbr(); _ = n.Close(); st.Close() })
	return n
}

type r992Netz struct{ *p2p.Node }

func (a r992Netz) ID() interface{ String() string } { return a.Node.ID() }
func (a r992Netz) Peers() (aus []interface{ String() string }) {
	for _, p := range a.Node.Peers() {
		aus = append(aus, p)
	}
	return
}

// r992Alt: ein Node mit Stand vor R992 (ohne Rohübertragung).
type r992Alt struct{ P2PAdapter }

// Neu↔neu, neu↔alt, alt↔neu: Ein 16-MB-Stück muss in jeder Paarung ankommen.
func TestChunkUebertragungR992(t *testing.T) {
	daten := make([]byte, ChunkSize)
	_, _ = rand.Read(daten)
	summe := blake3Sum256(daten)
	kennung := hex.EncodeToString(summe[:])
	for _, f := range []struct {
		name       string
		altA, altB bool
	}{{"beide neu", false, false}, {"Anbieter alt", false, true}, {"Frager alt", true, false}} {
		t.Run(f.name, func(t *testing.T) {
			a, b := r992Node(t), r992Node(t)
			verbunden := false
			for _, adr := range b.Addrs() {
				if a.ConnectToPeer(context.Background(), adr) == nil {
					verbunden = true
					break
				}
			}
			if !verbunden {
				t.Skip("keine Verbindung zwischen den Testnodes: ", b.Addrs())
			}
			bau := func(n *p2p.Node, alt bool) *FileStore {
				var netz P2PAdapter = r992Netz{n}
				if alt {
					netz = r992Alt{netz}
				}
				fs, err := New(Config{DataDir: t.TempDir(), OfferGB: 1, AllocGB: 1, PeerID: n.ID().String()}, netz, zap.NewNop())
				if err != nil {
					t.Fatal(err)
				}
				return fs
			}
			fa, fb := bau(a, f.altA), bau(b, f.altB)
			ctx, abbr := context.WithTimeout(context.Background(), 60*time.Second)
			defer abbr()
			var v, n runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&v)
			t0 := time.Now()
			if err := fa.replicateChunkToPeer(ctx, b.ID().String(), kennung, daten); err != nil {
				t.Fatal("ablegen: ", err)
			}
			zurueck, err := fa.fetchChunkFromPeers(ctx, kennung, []string{b.ID().String()})
			if err != nil || !bytes.Equal(zurueck, daten) {
				t.Fatal("holen: ", err, len(zurueck))
			}
			d := time.Since(t0)
			runtime.ReadMemStats(&n)
			t.Logf("belegt %d MB, %v", (n.TotalAlloc-v.TotalAlloc)>>20, d)
			_ = fb
		})
	}
}
