package chain

// Welcher Ast wird vom Netz getragen? (R996)
//
// Bei einer Abzweigung entschied allein der erste abweichende Block. Für zwei
// gleichzeitig gebaute Blöcke ist das richtig, nach einer langen Trennung nicht:
// Ein Validator, der zwei Wochen allein in einem anderen Netz weitergebaut
// hatte, besaß den „besseren“ ersten Block. Alle anderen hätten dafür 120.000
// gemeinsame Blöcke verwerfen müssen; das verhindert MaxAstRueckbau – aber der
// Abgeschnittene hielt sich weiter für im Recht, und die Chain blieb gespalten.
//
// Sind beide Äste mindestens AstBeweis Blöcke lang, gilt deshalb zuerst: Der
// Ast, an dem mehrere Validatoren bauen, geht vor dem, den einer allein baut.
// Beide Seiten kommen dabei zum selben Schluss, weil sich die Bedingungen
// ausschließen. Trifft es auf beide oder keinen zu, bleibt die alte Regel.

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// AstBeweis: so viele Blöcke vom Ende eines Astes werden betrachtet.
const AstBeweis = 60

// EigenerAstGetragen: Bauen am Ende des eigenen Astes mehrere Validatoren?
func (bc *Blockchain) EigenerAstGetragen(vorfahr uint64) bool {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	if bc.height < vorfahr+AstBeweis {
		return false
	}
	wer := map[Address]bool{}
	for h := bc.height - AstBeweis + 1; h <= bc.height; h++ {
		b, err := bc.loadBlock(h)
		if err != nil {
			return false
		}
		wer[b.Header.Proposer] = true
	}
	return len(wer) >= 2
}

// FremderAstGetragen prüft das Ende eines anderen Astes (Wire-JSON, aufsteigend):
// lückenlos verkettet, frisch, jeder Block von seinem Erzeuger unterschrieben –
// und mindestens zwei ANDERE berechtigte Validatoren daran beteiligt. nil = ja.
func (bc *Blockchain) FremderAstGetragen(ende [][]byte, vorfahr uint64) error {
	if len(ende) < AstBeweis {
		return errors.New("chain: zu wenige Blöcke als Beleg")
	}
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	if bc.head == nil || bc.state == nil {
		return errors.New("chain: nicht bereit")
	}
	// Berechtigt: Gründer, wer kurz vor der Abzweigung gebaut hat, wer Stake hat.
	erlaubt := map[Address]bool{}
	gruender := map[Address]bool{}
	for _, a := range foundingAddrs() {
		erlaubt[a], gruender[a] = true, true
	}
	von := uint64(1)
	if vorfahr > ValidatorLookback {
		von = vorfahr - ValidatorLookback + 1
	}
	for h := von; h <= vorfahr; h++ {
		if b, err := bc.loadBlock(h); err == nil {
			erlaubt[b.Header.Proposer] = true
		}
	}
	bekannt, fremde, gruenderDabei := map[Address]bool{}, map[Address]bool{}, false
	var davor *BlockHeader
	for _, roh := range ende {
		var w wireBlock
		if err := json.Unmarshal(roh, &w); err != nil {
			return err
		}
		blk, err := wireToBlock(&w)
		if err != nil {
			return err
		}
		h := blk.Header
		if davor == nil {
			if h.Height <= vorfahr {
				return errors.New("chain: Beleg beginnt vor der Abzweigung")
			}
		} else if h.Height != davor.Height+1 || h.PrevHash != davor.Hash() || h.Timestamp < davor.Timestamp {
			return errors.New("chain: Beleg ist nicht verkettet")
		}
		if h.FeeCollector != bc.head.FeeCollector {
			return errors.New("chain: Beleg gehört zu einer anderen Chain")
		}
		signer, err := RecoverBlockSigner(blk)
		if err != nil {
			return err
		}
		if signer != h.Proposer {
			return errors.New("chain: Block im Beleg nicht von seinem Erzeuger unterschrieben")
		}
		if err := verifyPQBlock(blk, bc.state.pqKeys[signer]); err != nil {
			return err
		}
		if signer != bc.proposer {
			fremde[signer] = true
			gruenderDabei = gruenderDabei || gruender[signer]
			if erlaubt[signer] || bc.state.Stake(signer).Sign() > 0 {
				bekannt[signer] = true
			}
		}
		davor = &blk.Header
	}
	jetzt := time.Now().Unix()
	if alter := jetzt - int64(davor.Timestamp); alter > 1800 || alter < -60 {
		return fmt.Errorf("chain: letzter Block des Belegs ist %d s alt", alter)
	}
	// Wer erst NACH der Trennung Validator wurde, ist hier unbekannt. Er zählt,
	// wenn ein Gründer mitbaut: Der hat ihn über seine Blöcke bestätigt.
	if len(bekannt) >= 2 || (gruenderDabei && len(fremde) >= 2) {
		return nil
	}
	return fmt.Errorf("chain: nur %d andere berechtigte Validatoren im Beleg", len(bekannt))
}

// TransaktionenAb: alle Transaktionen des eigenen Astes nach dem Vorfahren –
// damit ein Astwechsel nichts stillschweigend verwirft.
func (bc *Blockchain) TransaktionenAb(vorfahr uint64) (txs []*Transaction) {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	for h := vorfahr + 1; h <= bc.height; h++ {
		if b, err := bc.loadBlock(h); err == nil {
			txs = append(txs, b.Transactions...)
		}
	}
	return txs
}
