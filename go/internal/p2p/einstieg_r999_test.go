package p2p

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/fundus/node/internal/config"
	"github.com/fundus/node/internal/storage"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/multiformats/go-multiaddr"
	"go.uber.org/zap"
)

func TestEinstiegMehrereAdressenR999(t *testing.T) {
	// auch dann nur einmal, wenn dieselben Adressen in der Konfiguration stehen
	_, fern := einstiegListe(&config.Config{BootstrapPeers: Einstiegspunkte}, "ich")
	if len(fern) != 1 || len(fern[0].Addrs) != 2 {
		t.Fatal(fern)
	}
	// Installationen mit R998 haben nur die Domain eingetragen
	_, fern = einstiegListe(&config.Config{BootstrapPeers: Einstiegspunkte[:1]}, "ich")
	if len(fern) != 1 || len(fern[0].Addrs) != 2 {
		t.Fatal(fern)
	}
	ip := fern[0].Addrs[1]
	if v, _ := ip.ValueForProtocol(multiaddr.P_SNI); v != "fnd.resolve.bar" || !istWebsocket(ip) || heimnetzAdresse(ip) {
		t.Fatal(ip)
	}
	if b, _ := os.ReadFile("../../../bootstrap-peers.txt"); len(b) > 0 {
		for _, e := range Einstiegspunkte {
			if !strings.Contains(string(b), "\n"+e+"\n") {
				t.Error("fehlt in bootstrap-peers.txt: ", e)
			}
		}
	}
}

// Mit echtem nginx: Der Nameserver antwortet nie, die feste IP führt trotzdem hin.
// R999_IP z. B. /ip4/127.0.0.1/tcp/8443/tls/sni/localhost/ws
func TestVerbindetOhneDNSR999(t *testing.T) {
	ip := os.Getenv("R999_IP")
	if ip == "" {
		t.Skip()
	}
	altGo, altDial := net.DefaultResolver.PreferGo, net.DefaultResolver.Dial
	net.DefaultResolver.PreferGo = true
	net.DefaultResolver.Dial = func(ctx context.Context, _, _ string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	defer func() { net.DefaultResolver.PreferGo, net.DefaultResolver.Dial = altGo, altDial }()
	neu := func(c config.Config) *Node {
		dir := t.TempDir()
		st, err := storage.New(dir, zap.NewNop())
		if err != nil {
			t.Fatal(err)
		}
		c.DataDir, c.P2PHost = dir, "127.0.0.1"
		ctx, ab := context.WithCancel(context.Background())
		n, err := NewNode(ctx, &c, st, zap.NewNop())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ab(); _ = n.Close(); st.Close() })
		return n
	}
	treff := neu(config.Config{P2PDomain: "fnd.beispiel.de", P2PWSPort: 4003, P2PReachability: "auto"})
	gast := neu(config.Config{P2PReachability: "private", P2PDomain: "aus"})
	ctx, ab := context.WithTimeout(context.Background(), 20*time.Second)
	defer ab()
	dns := multiaddr.StringCast("/dns4/fnd.resolve.bar/tcp/8443/tls/ws")
	t0 := time.Now()
	if err := gast.host.Connect(ctx, peer.AddrInfo{ID: treff.ID(), Addrs: []multiaddr.Multiaddr{dns, multiaddr.StringCast(ip)}}); err != nil {
		t.Fatal(time.Since(t0), err)
	}
	t.Log("verbunden nach", time.Since(t0))
	if gast.host.Network().Connectedness(treff.ID()) != network.Connected || time.Since(t0) > 8*time.Second {
		t.Fatal("zu langsam oder nicht verbunden")
	}
	// falscher Name im Zertifikat → abgelehnt
	g2 := neu(config.Config{P2PReachability: "private", P2PDomain: "aus"})
	falsch := multiaddr.StringCast("/ip4/127.0.0.1/tcp/8443/tls/sni/fremd.beispiel/ws")
	if err := g2.host.Connect(ctx, peer.AddrInfo{ID: treff.ID(), Addrs: []multiaddr.Multiaddr{falsch}}); err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("falsches Zertifikat angenommen: ", err)
	}
}
