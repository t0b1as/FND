package p2p

// Treffpunkt im Internet (R998).
//
// Nodes hinter fremden Routern fanden sich zwar über das DHT, kamen aber nicht
// zueinander durch: Es gab keinen Fundus-Node, der von außen erreichbar ist –
// also weder einen Vermittler für das Hole Punching noch einen festen Einstieg.
//
// Ein Node mit eigener Domain und gültigem Zertifikat ist längst über Port 443
// erreichbar. Er nimmt dort jetzt auch Node-Verbindungen an: nginx reicht
// WebSocket-Anfragen an einen Lauscher auf 127.0.0.1 weiter. Am Router ist dafür
// nichts zu ändern, und Netze, die nur Webseiten erlauben, lassen es durch.
//
// Vermitteln heißt vor allem: zwei Nodes miteinander bekannt machen, damit sie
// sich direkt verbinden. Klappt das nicht, reicht der Vermittler Kleines durch.

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/fundus/node/internal/config"
	"github.com/libp2p/go-libp2p/core/event"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/net/swarm"
	pbv2 "github.com/libp2p/go-libp2p/p2p/protocol/circuitv2/pb"
	"github.com/multiformats/go-multiaddr"
	madns "github.com/multiformats/go-multiaddr-dns"
	"go.uber.org/zap"
)

// Einstiegspunkte, die jeder Node kennt – zusätzlich zu FUNDUS_BOOTSTRAP_PEERS.
// Mehrere Adressen desselben Nodes sind erlaubt. Die feste IP (R999) wirkt auch,
// wenn der DNS-Anbieter der Domain ausfällt; das Zertifikat wird dabei weiter
// gegen die Domain geprüft (sni).
var Einstiegspunkte = []string{
	"/dns4/fnd.resolve.bar/tcp/443/tls/ws/p2p/12D3KooWBTegZKTKnEHKwAA3HY5QFk18xqrD9FUyjCKwVuVH2sJS",
	"/ip4/185.103.193.128/tcp/443/tls/sni/fnd.resolve.bar/ws/p2p/12D3KooWBTegZKTKnEHKwAA3HY5QFk18xqrD9FUyjCKwVuVH2sJS",
}

const (
	einstiegTakt      = 45 * time.Second
	rohVermitteltMax  = 256 << 10 // größere Dateistücke gehen nur direkt
	tlsZertifikat     = "/etc/fundus/tls/fundus.crt"
	vermittlungTagMax = 5 << 30 // Vorgabe: 5 GB am Tag
)

// oeffentlicheDomain: Domain, unter der dieser Node per HTTPS mit gültigem
// Zertifikat erreichbar ist ("" = keine). Maßgeblich ist das Zertifikat – das
// gibt es nur, wenn die Domain nachweislich hierher führt. Eine Adresse aus
// Seitenaufrufen (Host-Kopf) wäre fälschbar.
func oeffentlicheDomain(cfg *config.Config) string {
	switch d := strings.TrimSpace(cfg.P2PDomain); strings.ToLower(d) {
	case "":
	case "aus", "off", "0", "false":
		return ""
	default:
		return d
	}
	if b, err := os.ReadFile(tlsZertifikat); err == nil {
		var kette []*x509.Certificate
		for {
			var p *pem.Block
			if p, b = pem.Decode(b); p == nil {
				break
			}
			if c, err := x509.ParseCertificate(p.Bytes); err == nil {
				kette = append(kette, c)
			}
		}
		return domainAus(kette, nil, time.Now())
	}
	// Datei nicht lesbar: den eigenen Webserver fragen. Geprüft wird in domainAus.
	c, err := tls.DialWithDialer(&net.Dialer{Timeout: 3 * time.Second}, "tcp", "127.0.0.1:443", &tls.Config{InsecureSkipVerify: true}) //nolint:gosec
	if err != nil {
		return ""
	}
	defer c.Close()
	return domainAus(c.ConnectionState().PeerCertificates, nil, time.Now())
}

func domainAus(kette []*x509.Certificate, wurzeln *x509.CertPool, jetzt time.Time) string {
	if len(kette) == 0 {
		return ""
	}
	zwischen := x509.NewCertPool()
	for _, c := range kette[1:] {
		zwischen.AddCert(c)
	}
	for _, d := range kette[0].DNSNames {
		if strings.HasPrefix(d, "*") || !strings.Contains(d, ".") || net.ParseIP(d) != nil {
			continue
		}
		if _, err := kette[0].Verify(x509.VerifyOptions{DNSName: d, Roots: wurzeln, Intermediates: zwischen, CurrentTime: jetzt}); err == nil {
			return d
		}
	}
	return ""
}

func domainAdresse(domain string) multiaddr.Multiaddr {
	m, err := multiaddr.NewMultiaddr("/dns4/" + domain + "/tcp/443/tls/ws")
	if err != nil {
		return nil
	}
	return m
}

func istWebsocket(m multiaddr.Multiaddr) bool {
	for _, p := range m.Protocols() {
		if p.Code == multiaddr.P_WS || p.Code == multiaddr.P_WSS {
			return true
		}
	}
	return false
}

// einstiegListe trennt die Startadressen: gewöhnliche werden sofort angewählt,
// die über das Internet erst, wenn sich im Heimnetz nichts gefunden hat. Sonst
// liefe die Verbindung zweier Pis im selben Haus über den Router nach draußen.
func einstiegListe(cfg *config.Config, ich peer.ID) (sofort []string, fern []peer.AddrInfo) {
	stelle := map[peer.ID]int{}
	for i, a := range append(append([]string(nil), cfg.BootstrapPeers...), Einstiegspunkte...) {
		m, err := multiaddr.NewMultiaddr(a)
		if err != nil {
			if i < len(cfg.BootstrapPeers) {
				sofort = append(sofort, a) // Fehlermeldung wie bisher
			}
			continue
		}
		ai, err := peer.AddrInfoFromP2pAddr(m)
		if err == nil && istWebsocket(m) {
			if ai.ID == ich {
				continue
			}
			if k, da := stelle[ai.ID]; !da {
				stelle[ai.ID] = len(fern)
				fern = append(fern, *ai)
			} else if !multiaddr.Contains(fern[k].Addrs, ai.Addrs[0]) {
				fern[k].Addrs = append(fern[k].Addrs, ai.Addrs...)
			}
		} else if i < len(cfg.BootstrapPeers) {
			sofort = append(sofort, a)
		}
	}
	return
}

func (n *Node) einstiegHalten(ctx context.Context, l []peer.AddrInfo, takt time.Duration) {
	if len(l) == 0 {
		return
	}
	fehlt := map[peer.ID]int{}
	t := time.NewTicker(takt)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		for _, ai := range l {
			if n.host.Network().Connectedness(ai.ID) == network.Connected {
				fehlt[ai.ID] = 0
				continue
			}
			if fehlt[ai.ID]++; fehlt[ai.ID] < 2 {
				continue
			}
			c, ab := context.WithTimeout(ctx, 20*time.Second)
			err := n.host.Connect(c, ai)
			ab()
			if err == nil {
				n.host.ConnManager().Protect(ai.ID, "fundus-bootstrap")
				n.trackPeer(ai.ID)
				n.log.Info("Mit dem Treffpunkt im Internet verbunden", zap.String("peer", ai.ID.String()))
			} else if fehlt[ai.ID] == 2 || fehlt[ai.ID]%80 == 0 { // einmal, dann stündlich
				n.log.Warn("Treffpunkt im Internet nicht erreichbar", zap.String("peer", ai.ID.String()), zap.Error(err))
			}
		}
	}
}

// namenAufloeser begrenzt die Namensauflösung beim Verbinden (R999). libp2p löst
// erst alle Namen eines Peers auf und wählt dann: Antwortet ein Nameserver nicht,
// verbraucht das Warten die ganze Zeit, und die bekannte IP käme nie dran.
type namenAufloeser struct {
	network.MultiaddrDNSResolver
	frist time.Duration
}

func neuerNamenAufloeser() namenAufloeser {
	return namenAufloeser{swarm.ResolverFromMaDNS{Resolver: madns.DefaultResolver}, 4 * time.Second}
}

func (a namenAufloeser) ResolveDNSComponent(ctx context.Context, m multiaddr.Multiaddr, max int) ([]multiaddr.Multiaddr, error) {
	c, ab := context.WithTimeout(ctx, a.frist)
	defer ab()
	return a.MultiaddrDNSResolver.ResolveDNSComponent(c, m, max)
}

// ── Grenze für durchgereichte Daten ─────────────────────────────────────────

var errNurVermittelt = errors.New("p2p: nur über einen Vermittler verbunden – große Dateien gehen nur direkt")

// vermittlungZaehler zählt, was dieser Node für andere durchreicht. Ist die
// Tagesmenge erreicht, macht er keine neuen Vermittlungen mehr auf. Der Kontakt
// zu ihm selbst ist davon nicht betroffen.
type vermittlungZaehler struct {
	mu    sync.Mutex
	tag   string
	bytes int64
	max   int64
	offen int
}

func (v *vermittlungZaehler) heuteLocked() {
	if t := time.Now().Format("20060102"); t != v.tag {
		v.tag, v.bytes = t, 0
	}
}

func (v *vermittlungZaehler) frei() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.heuteLocked()
	return v.max <= 0 || v.bytes < v.max
}

func (v *vermittlungZaehler) stand() (bytes, max int64, offen int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.heuteLocked()
	return v.bytes, v.max, v.offen
}

// Schnittstelle relay.MetricsTracer
func (v *vermittlungZaehler) BytesTransferred(n int) {
	v.mu.Lock()
	v.heuteLocked()
	v.bytes += int64(n)
	v.mu.Unlock()
}
func (v *vermittlungZaehler) ConnectionOpened() {
	v.mu.Lock()
	v.offen++
	v.mu.Unlock()
}
func (v *vermittlungZaehler) ConnectionClosed(time.Duration) {
	v.mu.Lock()
	v.offen--
	v.mu.Unlock()
}
func (v *vermittlungZaehler) RelayStatus(bool)                      {}
func (v *vermittlungZaehler) ConnectionRequestHandled(pbv2.Status)  {}
func (v *vermittlungZaehler) ReservationAllowed(bool)               {}
func (v *vermittlungZaehler) ReservationClosed(int)                 {}
func (v *vermittlungZaehler) ReservationRequestHandled(pbv2.Status) {}

// erreichbarkeitVerfolgen merkt sich, was die Rückwahlprobe ergibt.
func (n *Node) erreichbarkeitVerfolgen(ctx context.Context) {
	sub, err := n.host.EventBus().Subscribe(new(event.EvtLocalReachabilityChanged))
	if err != nil {
		return
	}
	go func() {
		defer sub.Close()
		for {
			select {
			case <-ctx.Done():
				return
			case e, ok := <-sub.Out():
				if !ok {
					return
				}
				if r, ok := e.(event.EvtLocalReachabilityChanged); ok {
					n.erreichbar.Store(int32(r.Reachability))
				}
			}
		}
	}()
}
