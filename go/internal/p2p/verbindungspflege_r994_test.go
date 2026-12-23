package p2p

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/network"
	"github.com/multiformats/go-multiaddr"
)

// Nach einer Trennung vergisst libp2p Protokolle und Adressen des anderen Nodes.
// Die Verbindung muss trotzdem wieder zustande kommen – auch nach Neustart.
func TestWiederverbindenR994(t *testing.T) {
	a, b := r992Paar(t)
	b.RegisterProtocol("/fundus/test/1", func(string, []byte) []byte { return []byte("ok") })
	warte := func(was string, f func() bool) {
		t.Helper()
		for i := 0; i < 100; i++ {
			if f() {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal(was)
	}
	warte("b nicht als Fundus-Node erkannt", func() bool { return a.isFundusPeer(b.ID()) })
	ctx, sem := context.Background(), make(chan struct{}, 4)
	a.pflegeRunde(ctx, sem)
	if len(a.pflege.nodes) != 1 {
		t.Fatal("nicht gemerkt: ", len(a.pflege.nodes))
	}
	// Testnodes lauschen auf 127.0.0.1; das wird absichtlich nicht gemerkt.
	adr := ""
	for _, m := range b.host.Network().ListenAddresses() {
		if _, ok := extractIPv4(m.String()); ok && strings.Contains(m.String(), "/tcp/") {
			adr = m.String()
			break
		}
	}
	if x := nutzbareAdressen(append(b.host.Network().ListenAddresses(), multiaddr.StringCast("/p2p-circuit"), multiaddr.StringCast("/ip4/10.1.2.3/tcp/4001"))); len(x) != 1 {
		t.Fatal("Adressen: ", x)
	}
	a.pflege.nodes[b.ID()].Adressen = []string{adr}
	a.pflege.gesichert = time.Time{}

	trennen := func() {
		_ = a.host.Network().ClosePeer(b.ID())
		_ = b.host.Network().ClosePeer(a.ID())
		warte("nicht getrennt", func() bool { return a.host.Network().Connectedness(b.ID()) == network.NotConnected })
		a.host.Peerstore().RemovePeer(b.ID())
		a.host.Peerstore().ClearAddrs(b.ID())
	}
	runden := 0
	da := func() bool { // wie im Betrieb: der nächste Takt versucht es erneut
		if a.host.Network().Connectedness(b.ID()) == network.Connected {
			return true
		}
		if runden++; runden%10 == 0 {
			a.pflegeRunde(ctx, sem)
		}
		return false
	}

	trennen()
	if a.isFundusPeer(b.ID()) {
		t.Fatal("Testannahme falsch: libp2p kennt den Peer noch")
	}
	a.pflegeRunde(ctx, sem)
	warte("nicht wieder verbunden", da)

	// Neustart: Gemerktes kommt aus der Datei.
	warte("Protokolle fehlen", func() bool { return a.isFundusPeer(b.ID()) })
	a.pflege.mu.Lock()
	a.pflege.gesichert = time.Time{}
	a.pflege.mu.Unlock()
	a.pflegeRunde(ctx, sem)
	a.pflegeLaden()
	if len(a.pflege.nodes) != 1 {
		t.Fatal("nach Neustart vergessen")
	}
	a.pflege.nodes[b.ID()].Adressen = []string{adr}
	trennen()
	a.pflegeRunde(ctx, sem)
	warte("nach Neustart nicht verbunden", da)
}
