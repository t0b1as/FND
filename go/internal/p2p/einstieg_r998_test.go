package p2p

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"os"
	"testing"
	"time"

	"github.com/fundus/node/internal/config"
	"github.com/fundus/node/internal/storage"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/protocol/circuitv2/client"
	"github.com/multiformats/go-multiaddr"
	"go.uber.org/zap"
)

func r998Zert(t *testing.T, namen []string, eltern *x509.Certificate, ek *ecdsa.PrivateKey, bis time.Time) (*x509.Certificate, *ecdsa.PrivateKey) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	v := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "x"}, DNSNames: namen,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: bis, IsCA: eltern == nil, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	if eltern == nil {
		eltern, ek = v, k
	}
	b, err := x509.CreateCertificate(rand.Reader, v, eltern, &k.PublicKey, ek)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := x509.ParseCertificate(b)
	return c, k
}

func TestDomainAusZertifikatR998(t *testing.T) {
	ca, ck := r998Zert(t, nil, nil, nil, time.Now().Add(time.Hour))
	wurzel := x509.NewCertPool()
	wurzel.AddCert(ca)
	gut, _ := r998Zert(t, []string{"fnd.beispiel.de"}, ca, ck, time.Now().Add(time.Hour))
	alt, _ := r998Zert(t, []string{"fnd.beispiel.de"}, ca, ck, time.Now().Add(-time.Minute))
	selbst, _ := r998Zert(t, []string{"fnd.beispiel.de"}, nil, nil, time.Now().Add(time.Hour))
	pi, _ := r998Zert(t, []string{"fundus", "10.10.11.71"}, ca, ck, time.Now().Add(time.Hour))
	for _, x := range []struct {
		c    *x509.Certificate
		soll string
	}{{gut, "fnd.beispiel.de"}, {alt, ""}, {selbst, ""}, {pi, ""}} {
		if d := domainAus([]*x509.Certificate{x.c}, wurzel, time.Now()); d != x.soll {
			t.Errorf("%v → %q, erwartet %q", x.c.DNSNames, d, x.soll)
		}
	}
	if domainAus(nil, wurzel, time.Now()) != "" {
		t.Error("ohne Zertifikat")
	}
}

func TestEinstiegListeR998(t *testing.T) {
	treff, _ := peer.AddrInfoFromString(Einstiegspunkte[0])
	heim := "/ip4/10.10.11.39/tcp/4001/p2p/12D3KooWFvYsuvWEpyAVZntVJ1wnVAhxQxYurNSesjpWVz4KbuWC"
	sofort, fern := einstiegListe(&config.Config{BootstrapPeers: []string{heim, Einstiegspunkte[0]}}, "ich")
	if len(sofort) != 1 || len(fern) != 1 || fern[0].ID != treff.ID {
		t.Fatal(sofort, fern)
	}
	if _, fern := einstiegListe(&config.Config{}, treff.ID); len(fern) != 0 {
		t.Fatal("Treffpunkt wählt sich selbst an")
	}
	for a, soll := range map[string]bool{"/ip4/127.0.0.1/tcp/5000/ws": false, "/ip4/127.0.0.1/tcp/5000": true, "/ip4/10.10.11.39/tcp/4001": true, "/ip4/8.8.8.8/tcp/4001": false} {
		if heimnetzAdresse(multiaddr.StringCast(a)) != soll {
			t.Errorf("Heimnetz falsch: %s", a)
		}
	}
}

func TestVermittlungGrenzeR998(t *testing.T) {
	v := &vermittlungZaehler{max: 100}
	v.BytesTransferred(99)
	if !v.frei() {
		t.Fatal("zu früh gesperrt")
	}
	v.BytesTransferred(1)
	if v.frei() {
		t.Fatal("nicht gesperrt")
	}
	v.tag = "19990101" // neuer Tag
	if !v.frei() {
		t.Fatal("neuer Tag beginnt nicht bei null")
	}
}

// Die Verbindungspflege muss auch ohne eingetragene Startadressen laufen.
func TestPflegeOhneStartadresseR998(t *testing.T) {
	a := r989Node(t)
	ctx, ab := context.WithCancel(context.Background())
	defer ab()
	if err := a.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		a.pflege.mu.Lock()
		da := a.pflege.nodes != nil
		a.pflege.mu.Unlock()
		if da {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("Verbindungspflege läuft nicht")
}

// Ganzer Weg mit echtem nginx und den echten Vorlagen: zwei Nodes hinter
// Routern verbinden sich über Port 443 mit dem Treffpunkt und über ihn
// miteinander. Nur mit R998_ADRESSE, sonst übersprungen.
func TestTreffpunktUeberNginxR998(t *testing.T) {
	adr := os.Getenv("R998_ADRESSE") // z. B. /dns4/localhost/tcp/8443/tls/ws
	if adr == "" {
		t.Skip()
	}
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
			ab()
			t.Fatal(err)
		}
		t.Cleanup(func() { ab(); _ = n.Close(); st.Close() })
		n.RegisterRoh("/fundus/r998/1", func(_ string, k, r []byte) ([]byte, []byte) {
			if string(k) == "gross" {
				return k, make([]byte, rohVermitteltMax+1)
			}
			return k, r
		})
		return n
	}
	treff := neu(config.Config{P2PDomain: "fnd.beispiel.de", P2PWSPort: 4003, P2PRelayService: true, P2PReachability: "auto"})
	ctx, ab := context.WithTimeout(context.Background(), 60*time.Second)
	defer ab()
	ma := multiaddr.StringCast(adr)
	var gaeste []*Node
	for i := 0; i < 12; i++ { // mehr als acht: alle kommen von 127.0.0.1
		g := neu(config.Config{P2PReachability: "private", P2PDomain: "aus"})
		go g.einstiegHalten(ctx, []peer.AddrInfo{{ID: treff.ID(), Addrs: []multiaddr.Multiaddr{ma}}}, 100*time.Millisecond)
		gaeste = append(gaeste, g)
	}
	for i, g := range gaeste {
		for k := 0; g.host.Network().Connectedness(treff.ID()) != network.Connected || treff.host.Network().Connectedness(g.ID()) != network.Connected || !treff.isFundusPeer(g.ID()); k++ {
			if k > 100 {
				t.Fatal("Gast ", i, " nicht verbunden")
			}
			time.Sleep(50 * time.Millisecond)
		}
		if treff.PeerImHeimnetz(g.ID().String()) {
			t.Fatal("Gast aus dem Internet gilt als Heimnetz")
		}
		if c := g.host.Network().ConnsToPeer(treff.ID()); len(c) == 0 || !istWebsocket(c[0].RemoteMultiaddr()) {
			t.Fatal("nicht über die Domain verbunden")
		}
	}
	// Große Datei direkt zum Treffpunkt: geht.
	gross := make([]byte, 16<<20)
	_, _ = rand.Read(gross)
	t0 := time.Now()
	if _, r, err := gaeste[0].FrageRoh(ctx, treff.ID().String(), "/fundus/r998/1", []byte("x"), gross); err != nil || !bytes.Equal(r, gross) {
		t.Fatal("16 MB über nginx: ", err)
	}
	t.Log("16 MB hin und zurück über nginx in", time.Since(t0))

	// Vermittlung zwischen zwei Gästen.
	// Die Zugangsregel gibt es einmal je Programm; hier laufen viele Nodes darin.
	fundusRelayACLInst.setPeerstore(treff.host.Peerstore())
	fundusRelayACLInst.setVermittlung(treff.vermittlung)
	for i, g := range gaeste {
		var err error
		for k := 0; k < 40; k++ { // der Dienst startet kurz nach dem Node
			if _, err = client.Reserve(ctx, g.host, peer.AddrInfo{ID: treff.ID()}); err == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if err != nil {
			t.Fatal("Gast ", i, " bekommt keinen Platz: ", err)
		}
	}
	b, c := gaeste[1], gaeste[2]
	umweg := multiaddr.StringCast(adr + "/p2p/" + treff.ID().String() + "/p2p-circuit")
	if err := c.host.Connect(network.WithAllowLimitedConn(ctx, "t"), peer.AddrInfo{ID: b.ID(), Addrs: []multiaddr.Multiaddr{umweg}}); err != nil {
		t.Fatal("Vermittlung: ", err)
	}
	if !isRelayedConn(c.host.Network().ConnsToPeer(b.ID())[0]) {
		t.Fatal("nicht vermittelt")
	}
	if b.PeerImHeimnetz(c.ID().String()) {
		t.Fatal("vermittelter Node gilt als Heimnetz")
	}
	if _, r, err := c.FrageRoh(ctx, b.ID().String(), "/fundus/r998/1", []byte("x"), []byte("klein")); err != nil || string(r) != "klein" {
		t.Fatal("Kleines wird nicht durchgereicht: ", err)
	}
	if _, _, err := c.FrageRoh(ctx, b.ID().String(), "/fundus/r998/1", []byte("x"), gross); err == nil {
		t.Fatal("große Datei über den Vermittler verschickt")
	}
	if _, _, err := c.FrageRoh(ctx, b.ID().String(), "/fundus/r998/1", []byte("gross"), nil); err == nil {
		t.Fatal("große Antwort über den Vermittler")
	}
	st := treff.NATStatus()
	if st["erreichbar"] != true || st["vermittelt_offen"].(int) < 1 {
		t.Fatal(st)
	}
	// Tagesmenge erreicht: keine neue Vermittlung, der Treffpunkt selbst bleibt erreichbar.
	treff.vermittlung.BytesTransferred(vermittlungTagMax)
	d := gaeste[3]
	if err := d.host.Connect(network.WithAllowLimitedConn(ctx, "t"), peer.AddrInfo{ID: b.ID(), Addrs: []multiaddr.Multiaddr{umweg}}); err == nil {
		t.Fatal("trotz Grenze vermittelt")
	}
	if _, _, err := d.FrageRoh(ctx, treff.ID().String(), "/fundus/r998/1", []byte("x"), nil); err != nil {
		t.Fatal(err)
	}
}
