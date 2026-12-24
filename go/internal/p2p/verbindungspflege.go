package p2p

// Verbindungen zu bekannten Fundus-Nodes halten (R994).
//
// Der frühere Pfleger wählte getrennte Nodes nur neu an, wenn libp2p noch
// wusste, dass sie Fundus sprechen. Dieses Wissen – und die Adressen – löscht
// libp2p aber eine Minute nach der Trennung. Dauerte eine Unterbrechung länger,
// wurde der andere Node nie wieder angewählt. Im Dezember 2026 baute deshalb
// ein Validator fast zwei Tage allein weiter, obwohl die anderen im selben Netz
// standen; sein Ast musste danach verworfen werden.
//
// Jetzt merkt sich der Node selbst, wen er als Fundus-Node kennengelernt hat und
// wo – auch über einen Neustart hinweg.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/net/swarm"
	"github.com/multiformats/go-multiaddr"
	"go.uber.org/zap"
)

const (
	pflegeTakt     = 45 * time.Second
	pflegeWarteMax = 10 * time.Minute
	pflegeBehalten = 30 * 24 * time.Hour
	pflegeNodesMax = 200
	pflegeAdrMax   = 12
)

type bekannterNode struct {
	Adressen []string  `json:"adressen"`
	Zuletzt  time.Time `json:"zuletzt"`

	naechster time.Time
	warte     time.Duration
	laeuft    bool
}

type verbindungsPflege struct {
	mu        sync.Mutex
	nodes     map[peer.ID]*bekannterNode
	gesichert time.Time
}

func (n *Node) pflegePfad() string {
	if n.cfg == nil || n.cfg.DataDir == "" {
		return ""
	}
	return filepath.Join(n.cfg.DataDir, "bekannte-nodes.json")
}

func (n *Node) pflegeLaden() {
	n.pflege.mu.Lock()
	defer n.pflege.mu.Unlock()
	n.pflege.nodes = map[peer.ID]*bekannterNode{}
	b, err := os.ReadFile(n.pflegePfad())
	if err != nil {
		return
	}
	var l map[string]*bekannterNode
	if json.Unmarshal(b, &l) != nil {
		return
	}
	for k, v := range l {
		pid, err := peer.Decode(k)
		if err == nil && v != nil && pid != n.host.ID() && time.Since(v.Zuletzt) < pflegeBehalten && len(n.pflege.nodes) < pflegeNodesMax {
			n.pflege.nodes[pid] = v
		}
	}
}

// connectionKeeper wählt bekannte, aber getrennte Fundus-Nodes regelmäßig neu
// an. Kommt die Verbindung über einen Relay zustande, startet libp2p von selbst
// das Hole Punching und wechselt bei Erfolg auf die direkte Verbindung.
func (n *Node) connectionKeeper(ctx context.Context) {
	n.pflegeLaden()
	t := time.NewTicker(pflegeTakt)
	defer t.Stop()
	sem := make(chan struct{}, 4) // höchstens 4 Wählversuche gleichzeitig
	for {
		n.pflegeRunde(ctx, sem)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (n *Node) pflegeRunde(ctx context.Context, sem chan struct{}) {
	jetzt := time.Now()
	p := &n.pflege
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.nodes == nil {
		p.nodes = map[peer.ID]*bekannterNode{}
	}
	// 1. Wer ist verbunden und spricht Fundus? Merken, samt Adressen.
	verbunden := 0
	var da []peer.ID
	for _, pid := range n.host.Network().Peers() {
		if n.host.Network().Connectedness(pid) == network.NotConnected || !n.isFundusPeer(pid) {
			continue
		}
		verbunden++
		da = append(da, pid)
		k := p.nodes[pid]
		if k == nil {
			if len(p.nodes) >= pflegeNodesMax {
				continue
			}
			k = &bekannterNode{}
			p.nodes[pid] = k
		}
		k.Zuletzt, k.warte, k.naechster = jetzt, 0, time.Time{}
		adr := n.host.Peerstore().Addrs(pid)
		for _, c := range n.host.Network().ConnsToPeer(pid) {
			if c.Stat().Direction == network.DirOutbound && !isRelayedConn(c) {
				adr = append(adr, c.RemoteMultiaddr()) // nachweislich erreichbar
			}
		}
		if a := nutzbareAdressen(adr); len(a) > 0 {
			k.Adressen = a
		}
	}
	if pfad := n.pflegePfad(); pfad != "" && len(p.nodes) > 0 && verbunden > 0 && jetzt.Sub(p.gesichert) > 10*time.Minute {
		p.gesichert = jetzt
		// Kennung als Text: json schriebe sonst die rohen Bytes der peer.ID.
		l := make(map[string]*bekannterNode, len(p.nodes))
		for pid, k := range p.nodes {
			l[pid.String()] = k
		}
		if b, err := json.Marshal(l); err == nil {
			if os.WriteFile(pfad+".tmp", b, 0o600) == nil {
				_ = os.Rename(pfad+".tmp", pfad)
			}
		}
	}
	for _, pid := range da {
		n.trackPeer(pid) // auch wer SICH mit uns verbunden hat, zählt als Peer
	}
	// 2. Wer fehlt? Neu anwählen, mit wachsendem Abstand. Ist gar kein
	// Fundus-Node verbunden, wird in jeder Runde gewählt.
	for pid, k := range p.nodes {
		if jetzt.Sub(k.Zuletzt) > pflegeBehalten {
			delete(p.nodes, pid)
			continue
		}
		if k.laeuft || n.host.Network().Connectedness(pid) != network.NotConnected {
			continue
		}
		if verbunden > 0 && jetzt.Before(k.naechster) {
			continue
		}
		k.warte = min(max(2*k.warte, time.Minute), pflegeWarteMax)
		k.naechster = jetzt.Add(k.warte)
		k.laeuft = true
		go n.neuAnwaehlen(ctx, sem, pid, k, append([]string(nil), k.Adressen...))
	}
}

func (n *Node) neuAnwaehlen(ctx context.Context, sem chan struct{}, pid peer.ID, k *bekannterNode, adressen []string) {
	defer func() {
		n.pflege.mu.Lock()
		k.laeuft = false
		n.pflege.mu.Unlock()
	}()
	select {
	case sem <- struct{}{}:
		defer func() { <-sem }()
	case <-ctx.Done():
		return
	}
	ai := peer.AddrInfo{ID: pid, Addrs: n.host.Peerstore().Addrs(pid)}
	for _, a := range adressen {
		if m, err := multiaddr.NewMultiaddr(a); err == nil {
			ai.Addrs = append(ai.Addrs, m)
		}
	}
	versuch := func() bool {
		if len(ai.Addrs) == 0 {
			return false
		}
		// libp2p sperrt eine Adresse nach Fehlversuchen für bis zu fünf Minuten.
		// Den Abstand bestimmt hier schon die Pflege.
		if s, ok := n.host.Network().(*swarm.Swarm); ok {
			s.Backoff().Clear(pid)
		}
		c, ab := context.WithTimeout(ctx, 15*time.Second)
		defer ab()
		return n.host.Connect(c, ai) == nil
	}
	// R998: zuerst nur im Heimnetz. Sonst gewinnt womöglich der Umweg über die
	// Domain, und der andere Pi gilt nicht mehr als Gerät im eigenen Netz.
	alle := ai.Addrs
	ai.Addrs = nil
	for _, m := range alle {
		if heimnetzAdresse(m) {
			ai.Addrs = append(ai.Addrs, m)
		}
	}
	ok := versuch()
	if !ok {
		ai.Addrs = alle
		ok = versuch()
	}
	if !ok && n.dht != nil { // Adresse geändert? Über das Netz neu suchen.
		c, ab := context.WithTimeout(ctx, 30*time.Second)
		neu, err := n.dht.FindPeer(c, pid)
		ab()
		if err == nil && len(neu.Addrs) > 0 {
			ai = neu
			ok = versuch()
		}
	}
	if ok {
		n.trackPeer(pid)
		n.log.Info("Verbindung zu bekanntem Node wiederhergestellt", zap.String("peer", pid.String()))
	}
}

// nutzbareAdressen: ohne Loopback, begrenzt, in fester Reihenfolge.
func nutzbareAdressen(l []multiaddr.Multiaddr) []string {
	var aus []string
	gesehen := map[string]bool{}
	for _, m := range l {
		if gesehen[m.String()] || strings.HasPrefix(m.String(), "/p2p-circuit") { // ohne Angabe des Relays nicht wählbar
			continue
		}
		gesehen[m.String()] = true
		if ip, ok := extractIPv4(m.String()); ok && len(ip) > 4 && ip[:4] == "127." {
			continue
		}
		aus = append(aus, m.String())
	}
	sort.Strings(aus)
	if len(aus) > pflegeAdrMax {
		// Heimnetz zuerst – dort stehen die Geräte, die sich nie verlieren sollten.
		var heim, rest []string
		for _, a := range aus {
			m, _ := multiaddr.NewMultiaddr(a)
			if m != nil && heimnetzAdresse(m) {
				heim = append(heim, a)
			} else {
				rest = append(rest, a)
			}
		}
		aus = append(heim, rest...)[:pflegeAdrMax]
	}
	return aus
}
