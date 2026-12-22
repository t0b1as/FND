package chain

// Prüfung eines konkurrierenden Blocks vor einem Astwechsel (R989).
//
// Bei einer Abzweigung entscheidet der erste abweichende Block: niedrigere
// Runde, sonst kleinerer Hash. Bis R988 wurde der Block des anderen Nodes dafür
// NICHT geprüft. Jeder Peer – auch einer ohne Stake – konnte einen erfundenen
// Block mit Runde 0 und kleinem Hash vorlegen und damit jeden Node dazu
// bringen, seine Chain bis zu einer frei wählbaren Höhe zurückzubauen und neu
// zu starten, alle zehn Minuten wieder.
//
// Jetzt zählt ein solcher Block nur, wenn er an unseren gemeinsamen Vorfahren
// anschließt und von einem damals berechtigten Validator unterschrieben ist.

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// MaxAstRueckbau: So viele Blöcke baut ein Node höchstens selbsttätig zurück
// (ein Tag bei 5 s). Tiefer nur, wenn der eigene Ast allein von ihm selbst
// stammt – dann war er abgeschnitten, und es geht nichts Gemeinsames verloren.
const MaxAstRueckbau uint64 = 17280

// PruefeKonkurrenzblock prüft den Block (Wire-JSON) eines anderen Nodes auf
// Höhe vorfahr+1 gegen die eigene Chain.
func (bc *Blockchain) PruefeKonkurrenzblock(data []byte, vorfahr uint64) error {
	var w wireBlock
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	blk, err := wireToBlock(&w)
	if err != nil {
		return err
	}
	bc.mu.RLock()
	defer bc.mu.RUnlock()

	k := vorfahr + 1
	if blk.Header.Height != k || k > bc.height {
		return errors.New("chain: Konkurrenzblock auf falscher Höhe")
	}
	eigen, err := bc.loadBlock(k)
	if err != nil {
		return err
	}
	// Beide Blöcke haben denselben Vorgänger und damit dasselbe Validator-Set.
	if blk.Header.PrevHash != eigen.Header.PrevHash {
		return errors.New("chain: Konkurrenzblock schließt nicht an den gemeinsamen Vorfahren an")
	}
	if blk.Header.FeeCollector != eigen.Header.FeeCollector || blk.Header.ValSetHash != eigen.Header.ValSetHash {
		return errors.New("chain: Konkurrenzblock nennt ein anderes Validator-Set")
	}
	if int64(blk.Header.Timestamp) > time.Now().Unix()+60 {
		return errors.New("chain: Konkurrenzblock liegt in der Zukunft")
	}
	if blk.Header.TxRoot != txRoot(blk.Transactions) {
		return errors.New("chain: tx_root des Konkurrenzblocks stimmt nicht")
	}
	signer, err := RecoverBlockSigner(blk)
	if err != nil {
		return err
	}
	if signer != blk.Header.Proposer {
		return errors.New("chain: Konkurrenzblock nicht vom angegebenen Proposer unterschrieben")
	}

	// Wer war auf dieser Höhe berechtigt? Gründer, Erzeuger der letzten Blöcke,
	// Staker. (Der Stake von damals ist nicht mehr bekannt, der heutige genügt
	// als Näherung; das Set selbst ist über ValSetHash schon festgenagelt.)
	erlaubt := signer == eigen.Header.Proposer
	var pqSchluessel bool // hat dieser Validator vorher schon doppelt unterschrieben?
	von := uint64(1)
	if vorfahr > ValidatorLookback {
		von = vorfahr - ValidatorLookback + 1
	}
	for h := von; h <= vorfahr; h++ {
		b, err := bc.loadBlock(h)
		if err != nil {
			continue
		}
		if b.Header.Proposer == signer {
			erlaubt = true
			// Schlank abgelegte Blöcke (R990) tragen sie nicht mehr – dann gilt
			// der hinterlegte Schlüssel.
			pqSchluessel = pqSchluessel || len(b.Commit) > 1 || h < bc.VollAb()
		}
	}
	for _, a := range foundingAddrs() {
		erlaubt = erlaubt || a == signer
	}
	if bc.state != nil {
		erlaubt = erlaubt || bc.state.Stake(signer).Sign() > 0
	}
	if !erlaubt {
		return fmt.Errorf("chain: %s war auf Höhe %d kein Validator", signer.Hex(), k)
	}
	if bc.state != nil && (pqSchluessel || len(blk.Commit) > 1) {
		if err := verifyPQBlock(blk, bc.state.pqKeys[signer]); err != nil {
			return err
		}
	}
	return nil
}

// RueckbauErlaubt: Darf dieser Node selbsttätig bis zum Vorfahren zurückbauen?
func (bc *Blockchain) RueckbauErlaubt(vorfahr uint64) error {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	if vorfahr >= bc.height || bc.height-vorfahr <= MaxAstRueckbau {
		return nil
	}
	for h := vorfahr + 1; h <= bc.height; h++ {
		b, err := bc.loadBlock(h)
		if err != nil {
			return err
		}
		if b.Header.Proposer != bc.proposer {
			return fmt.Errorf("chain: Rückbau um %d Blöcke verweigert (höchstens %d) – der eigene Ast enthält Blöcke anderer Validatoren",
				bc.height-vorfahr, MaxAstRueckbau)
		}
	}
	return nil
}
