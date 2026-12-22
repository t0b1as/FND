package chain

// R990: Alte Blöcke schlank ablegen.
//
// Seit Block 1.000.000 trägt jeder Block eine zweite, quantensichere
// Unterschrift (ML-DSA-65, 3309 Byte). Ein leerer Block belegt damit gut 4 kB,
// die Chain wächst um rund 72 MB am Tag.
//
// Gebraucht wird diese Unterschrift, um einen Block beim ANNEHMEN zu prüfen.
// Danach sichert die Verkettung: Jeder Kopf enthält den Hash seines Vorgängers.
// Blöcke, die tief genug liegen, werden deshalb ohne sie abgelegt – alles
// andere (Kopf, Transaktionen, secp256k1-Unterschrift) bleibt.
//
// Wer die Chain neu lädt, muss die Unterschriften aber prüfen können. Darum
// behalten die Gründungs-Validatoren den vollen Bestand; andere Nodes fragen
// für alte Blöcke dort (chainSyncResponse.VollAb). Je Node umstellbar mit
// FUNDUS_CHAIN_ARCHIV=1 (alles behalten) bzw. 0 (schlank).

import (
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
)

var schlankBucket = []byte("blocks_schlank")

// SchlankAbstand: So viele der jüngsten Blöcke bleiben vollständig – mehr, als
// ein Astwechsel zurückreichen darf (MaxAstRueckbau).
const SchlankAbstand uint64 = MaxAstRueckbau + 2720 // 20.000 Blöcke, gut ein Tag

const schlankStapel = 500

// freieSeitenGenug: Mehr freien Platz braucht die Datei nicht auf Vorrat. Die
// Liste der freien Seiten wird bei JEDEM Block mitgeschrieben – würde der ganze
// Altbestand auf einmal ausgeräumt, wäre sie über ein Megabyte groß und
// belastete die SD-Karte mehr, als das Ausräumen spart. So wird immer nur so
// viel frei, wie die nächsten Blöcke brauchen.
const freieSeitenGenug = 2000

// ArchivNode meldet, ob dieser Node alle Unterschriften behält.
func (bc *Blockchain) ArchivNode() bool {
	switch strings.TrimSpace(os.Getenv("FUNDUS_CHAIN_ARCHIV")) {
	case "1", "true", "ja":
		return true
	case "0", "false", "nein":
		return false
	}
	return isFoundingValidator(bc.proposer)
}

// VollAb: ab dieser Höhe liegen die Blöcke vollständig vor (1 = alle).
func (bc *Blockchain) VollAb() uint64 {
	if s, ok := bc.store.(*boltStore); ok {
		if h := s.schlankBis.Load(); h > 0 {
			return h + 1
		}
	}
	return 1
}

// SchlankHalten räumt im Hintergrund auf, bis ctx endet.
func (bc *Blockchain) SchlankHalten(ctx context.Context, melde func(string, uint64, int)) {
	if bc.ArchivNode() {
		return
	}
	warte := func(d time.Duration) bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(d):
			return true
		}
	}
	if !warte(5 * time.Minute) { // erst den Start hinter sich bringen
		return
	}
	for {
		gesamt := 0
		for {
			n, err := bc.schlankSchritt(schlankStapel)
			if err != nil {
				melde("Fehler: "+err.Error(), bc.VollAb(), gesamt)
				break
			}
			if n == 0 {
				break
			}
			gesamt += n
			if !warte(300 * time.Millisecond) {
				return
			}
		}
		if gesamt > 0 {
			melde("", bc.VollAb(), gesamt)
		}
		if !warte(30 * time.Minute) {
			return
		}
	}
}

// schlankSchritt legt bis zu max Blöcke schlank ab. Liefert, wie viele es waren.
func (bc *Blockchain) schlankSchritt(max int) (int, error) {
	s, ok := bc.store.(*boltStore)
	if !ok {
		return 0, nil
	}
	hoehe := bc.Height()
	if hoehe <= SchlankAbstand {
		return 0, nil
	}
	if s.db.Stats().FreePageN >= freieSeitenGenug {
		return 0, nil
	}
	return s.schlankAblegen(PQActivationHeight, hoehe-SchlankAbstand, max)
}

// schlankAblegen verschiebt Blöcke der Höhen von..bis ohne ML-DSA-Unterschrift
// in einen eigenen Bereich. Je Aufruf eine Transaktion: entweder ganz oder gar
// nicht. Die Datei wird dadurch nicht kleiner: Der freigewordene Platz nimmt
// die nächsten Blöcke auf, sie hört auf zu wachsen.
func (s *boltStore) schlankAblegen(von, bis uint64, max int) (int, error) {
	if h := s.schlankBis.Load(); h >= von {
		von = h + 1
	}
	if von == 0 || von > bis {
		return 0, nil
	}
	n, letzte := 0, uint64(0)
	err := s.db.Update(func(tx *bolt.Tx) error {
		voll := tx.Bucket(blocksBucket)
		schlank, err := tx.CreateBucketIfNotExists(schlankBucket)
		if err != nil {
			return err
		}
		schlank.FillPercent = 1.0 // wird nur hinten angehängt
		for h := von; h <= bis && n < max; h++ {
			k := heightKey(h)
			roh := voll.Get(k)
			if roh == nil {
				return fmt.Errorf("chain: Block %d fehlt", h)
			}
			blk, err := decodeBlockBinary(roh)
			if err != nil {
				return err
			}
			if len(blk.Commit) > 1 {
				blk.Commit = blk.Commit[:1]
			}
			neu := encodeBlockBinary(blk)
			// Gegenprobe, bevor das Original verschwindet.
			probe, err := decodeBlockBinary(neu)
			if err != nil || probe.Header.Hash() != blk.Header.Hash() || txRoot(probe.Transactions) != blk.Header.TxRoot {
				return fmt.Errorf("chain: Block %d ließ sich nicht verlustfrei ablegen", h)
			}
			if err := schlank.Put(k, neu); err != nil {
				return err
			}
			if err := voll.Delete(k); err != nil {
				return err
			}
			n++
			letzte = h
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if n > 0 {
		s.schlankBis.Store(letzte)
	}
	return n, nil
}

// schlankStandLesen: höchste schlank abgelegte Höhe (beim Öffnen).
func (s *boltStore) schlankStandLesen() {
	_ = s.db.View(func(tx *bolt.Tx) error {
		if b := tx.Bucket(schlankBucket); b != nil {
			if k, _ := b.Cursor().Last(); len(k) == 8 {
				s.schlankBis.Store(binary.BigEndian.Uint64(k))
			}
		}
		return nil
	})
}
