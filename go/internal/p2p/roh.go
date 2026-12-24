package p2p

// Übertragung großer Datenblöcke ohne JSON (R992).
//
// Chunks (bis 16 MiB) gingen als Base64 in einer JSON-Nachricht über die
// Leitung: ein Drittel mehr Daten, und beide Seiten hielten den Block mehrfach
// im Arbeitsspeicher – als Bytes, als Text und in mitwachsenden Puffern. Hier
// steht vor den Daten ihre Länge; der Empfänger belegt genau so viel und liest
// direkt hinein.
//
// Aufbau (beide Richtungen): 4 Byte Länge des Kopfes, 4 Byte Länge des Rumpfes,
// Kopf (JSON), Rumpf (Bytes).

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	libp2pprotocol "github.com/libp2p/go-libp2p/core/protocol"
)

const (
	rohKopfMax  = 64 << 10
	rohRumpfMax = 17 << 20 // ein Chunk mit etwas Luft
	rohZugleich = 4        // so viele große Übertragungen bedient ein Node zugleich
	rohJePeer   = 2        // davon höchstens so viele für denselben Peer
	rohWarten   = 20 * time.Second
)

// rohSperre begrenzt, wie viele große Blöcke gleichzeitig im Speicher liegen.
// Die Grenze je Peer verhindert, dass ein einzelner alle Plätze belegt.
type rohSperre struct {
	mu     sync.Mutex
	gesamt int
	je     map[string]int
	frei   chan struct{} // wird bei jeder Freigabe geschlossen und ersetzt
}

func neueRohSperre() *rohSperre {
	return &rohSperre{je: map[string]int{}, frei: make(chan struct{})}
}

func (r *rohSperre) nehmen(peerID string, warten time.Duration) bool {
	ende := time.NewTimer(warten)
	defer ende.Stop()
	for {
		r.mu.Lock()
		if r.gesamt < rohZugleich && r.je[peerID] < rohJePeer {
			r.gesamt++
			r.je[peerID]++
			r.mu.Unlock()
			return true
		}
		frei := r.frei
		r.mu.Unlock()
		select {
		case <-frei:
		case <-ende.C:
			return false
		}
	}
}

func (r *rohSperre) geben(peerID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gesamt--
	if r.je[peerID]--; r.je[peerID] <= 0 {
		delete(r.je, peerID)
	}
	close(r.frei)
	r.frei = make(chan struct{})
}

func rohSchreiben(w io.Writer, kopf, rumpf []byte) error {
	if len(kopf) > rohKopfMax || len(rumpf) > rohRumpfMax {
		return fmt.Errorf("p2p: Nachricht zu groß (%d/%d Bytes)", len(kopf), len(rumpf))
	}
	vor := make([]byte, 8, 8+len(kopf))
	binary.BigEndian.PutUint32(vor, uint32(len(kopf)))
	binary.BigEndian.PutUint32(vor[4:], uint32(len(rumpf)))
	if _, err := w.Write(append(vor, kopf...)); err != nil {
		return err
	}
	if len(rumpf) == 0 {
		return nil
	}
	_, err := w.Write(rumpf)
	return err
}

func rohLesen(r io.Reader) ([]byte, []byte, error) { return rohLesenBis(r, rohRumpfMax) }

func rohLesenBis(r io.Reader, rumpfMax uint32) (kopf, rumpf []byte, err error) {
	var vor [8]byte
	if _, err := io.ReadFull(r, vor[:]); err != nil {
		return nil, nil, err
	}
	k, l := binary.BigEndian.Uint32(vor[:4]), binary.BigEndian.Uint32(vor[4:])
	if k > rohKopfMax || l > rumpfMax {
		return nil, nil, fmt.Errorf("p2p: Nachricht zu groß (%d/%d Bytes)", k, l)
	}
	kopf = make([]byte, k)
	if _, err := io.ReadFull(r, kopf); err != nil {
		return nil, nil, err
	}
	if l > 0 {
		rumpf = make([]byte, l)
		if _, err := io.ReadFull(r, rumpf); err != nil {
			return nil, nil, err
		}
	}
	return kopf, rumpf, nil
}

// RegisterRoh nimmt Anfragen in dieser Form an.
func (n *Node) RegisterRoh(protocol string, h func(peerID string, kopf, rumpf []byte) ([]byte, []byte)) {
	sperre := neueRohSperre()
	n.host.SetStreamHandler(libp2pprotocol.ID(protocol), func(s network.Stream) {
		defer s.Close()
		von := s.Conn().RemotePeer().String()
		if !sperre.nehmen(von, rohWarten) {
			_ = s.Reset()
			return
		}
		defer sperre.geben(von)
		_ = s.SetReadDeadline(time.Now().Add(streamFrist))
		hoechstens := uint32(rohRumpfMax)
		vermittelt := isRelayedConn(s.Conn())
		if vermittelt { // R998: Große Dateien nicht über den Anschluss eines Dritten
			hoechstens = rohVermitteltMax
		}
		kopf, rumpf, err := rohLesenBis(s, hoechstens)
		if err != nil {
			_ = s.Reset()
			return
		}
		var ak, ar []byte
		fertig := n.sicherBeantworten(protocol, von, kopf, func(p string, k []byte) []byte {
			ak, ar = h(p, k, rumpf)
			return []byte{1}
		})
		if fertig == nil { // Programmfehler, schon gemeldet
			_ = s.Reset()
			return
		}
		rumpf = nil
		if vermittelt && len(ar) > rohVermitteltMax {
			_ = s.Reset()
			return
		}
		_ = s.SetWriteDeadline(time.Now().Add(streamFrist))
		if rohSchreiben(s, ak, ar) != nil {
			_ = s.Reset()
		}
	})
}

// FrageRoh stellt eine Anfrage in dieser Form.
func (n *Node) FrageRoh(ctx context.Context, peerID, protocol string, kopf, rumpf []byte) ([]byte, []byte, error) {
	pid, err := peer.Decode(peerID)
	if err != nil {
		return nil, nil, fmt.Errorf("p2p: ungültige Peer-ID %q: %w", peerID, err)
	}
	s, err := n.host.NewStream(network.WithAllowLimitedConn(ctx, "fundus"), pid, libp2pprotocol.ID(protocol))
	if err != nil {
		return nil, nil, fmt.Errorf("p2p: Stream zu %s öffnen: %w", peerID, err)
	}
	defer s.Close()
	frist := time.Now().Add(streamFrist)
	if dl, ok := ctx.Deadline(); ok {
		frist = dl
	}
	_ = s.SetDeadline(frist)
	if len(rumpf) > rohVermitteltMax && isRelayedConn(s.Conn()) {
		_ = s.Reset()
		return nil, nil, errNurVermittelt
	}
	if err := rohSchreiben(s, kopf, rumpf); err != nil {
		_ = s.Reset()
		return nil, nil, err
	}
	_ = s.CloseWrite()
	ak, ar, err := rohLesen(s)
	if err != nil {
		_ = s.Reset()
	}
	return ak, ar, err
}
