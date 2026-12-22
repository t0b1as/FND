package p2p

// Bestandsabgleich beim Verbinden (R991: nur Änderungen).
//
// Bis R990 schickte der gefragte Node seinen gesamten öffentlichen Bestand in
// einer Antwort. Das kostete beide Seiten viel Arbeitsspeicher, und ab 32 MB
// riss die Antwort ab – der Abgleich fiel dann still ganz aus.
//
// Jetzt: erst eine Liste aus Kennung und Stand, dann nur das, was hier fehlt
// oder dort neuer ist, in Paketen. Nodes vor R991 verstehen die Fragen nicht
// und antworten wie früher mit allem; das wird weiter angenommen.

import (
	"bytes"
	"context"
	"encoding/json"
	"time"

	"github.com/fundus/node/internal/storage"
	"github.com/libp2p/go-libp2p/core/peer"
	"go.uber.org/zap"
)

const (
	abgleichPaket = 250
	abgleichBytes = 6 << 20
)

type abgleichFrage struct {
	V   int                       `json:"v"`
	Art string                    `json:"art"` // "liste" | "hole"
	Ids []storage.Bestandseintrag `json:"ids,omitempty"`
}

type abgleichAntwort struct {
	Liste  []storage.Bestandseintrag `json:"liste,omitempty"`
	Saetze []json.RawMessage         `json:"saetze,omitempty"`
	Bis    int                       `json:"bis,omitempty"` // so viele der Kennungen sind bearbeitet
}

// syncFromPeer holt vom Peer, was hier fehlt oder veraltet ist.
func (n *Node) syncFromPeer(id peer.ID) {
	// Kurz warten bis die Verbindung/Protokolle ausgehandelt sind
	time.Sleep(2 * time.Second)
	n.abgleichMu.Lock()
	defer n.abgleichMu.Unlock()
	erhalten, neu, err := n.abgleichen(id.String())
	if err != nil {
		n.log.Debug("Bestandsabgleich fehlgeschlagen", zap.String("peer", id.String()), zap.Error(err))
		return
	}
	n.log.Info("Bestandsabgleich abgeschlossen", zap.String("peer", id.String()),
		zap.Int("dort", erhalten), zap.Int("geholt", neu))
}

// abgleichen liefert, wie viele Einträge der Peer nannte und wie viele davon
// geholt wurden.
func (n *Node) abgleichen(peerID string) (dort, geholt int, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	frage := func(f abgleichFrage) ([]byte, error) {
		f.V = 2
		raw, _ := json.Marshal(f)
		c, ab := context.WithTimeout(ctx, 45*time.Second)
		defer ab()
		return n.SendAndReceive(c, peerID, SyncProtocol, raw)
	}
	raw, err := frage(abgleichFrage{Art: "liste"})
	if err != nil {
		return 0, 0, err
	}
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte("[")) { // Node vor R991: alles auf einmal
		var alle []*storage.Record
		if err := json.Unmarshal(raw, &alle); err != nil {
			return 0, 0, err
		}
		for _, r := range alle {
			if r != nil && n.store.PutSynced(r) == nil {
				geholt++
			}
		}
		return len(alle), geholt, nil
	}
	var a abgleichAntwort
	if err := json.Unmarshal(raw, &a); err != nil {
		return 0, 0, err
	}
	dort = len(a.Liste)
	fehlt := n.store.Fehlende(a.Liste)
	for len(fehlt) > 0 {
		paket := fehlt[:min(len(fehlt), abgleichPaket)]
		raw, err := frage(abgleichFrage{Art: "hole", Ids: paket})
		if err != nil {
			return dort, geholt, err
		}
		var a abgleichAntwort
		if err := json.Unmarshal(raw, &a); err != nil {
			return dort, geholt, err
		}
		if a.Bis < 1 || a.Bis > len(paket) {
			return dort, geholt, nil
		}
		for _, s := range a.Saetze {
			var r storage.Record
			if json.Unmarshal(s, &r) == nil && n.store.PutSynced(&r) == nil {
				geholt++
			}
		}
		fehlt = fehlt[a.Bis:]
	}
	return dort, geholt, nil
}

// abgleichBeantworten bedient die Anfragen anderer Nodes.
func (n *Node) abgleichBeantworten(peerID string, data []byte) []byte {
	var f abgleichFrage
	if json.Unmarshal(data, &f) != nil || f.V < 2 { // Node vor R991 ("SYNC")
		saetze, err := n.store.ListAllPublic()
		if err != nil {
			return []byte("[]")
		}
		out, err := json.Marshal(saetze)
		if err != nil {
			return []byte("[]")
		}
		n.log.Info("Peer-Sync: Bestand gesendet (Node vor R991)", zap.String("to", peerID), zap.Int("records", len(saetze)))
		return out
	}
	var a abgleichAntwort
	if f.Art == "hole" {
		groesse := 0
		for i, e := range f.Ids {
			if i >= abgleichPaket || groesse > abgleichBytes {
				break
			}
			a.Bis = i + 1
			r := n.store.OeffentlicherDatensatz(e.T, e.I)
			if r == nil {
				continue
			}
			b, err := json.Marshal(r)
			if err != nil {
				continue
			}
			groesse += len(b)
			a.Saetze = append(a.Saetze, b)
		}
	} else {
		a.Liste = n.store.Bestandsliste()
	}
	out, err := json.Marshal(a)
	if err != nil {
		return []byte("{}")
	}
	return out
}
