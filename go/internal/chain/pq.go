package chain

// Quantensichere Unterschriften (R957) – ML-DSA-65 zusätzlich zu secp256k1.
//
// Anlass: Die Warnungen vom Dezember 2026 vor 256-Bit-Kurven. Fällt secp256k1,
// lässt sich aus jedem öffentlichen Schlüssel der private errechnen – und der
// öffentliche Schlüssel steht in jeder Unterschrift. Darum hybrid: Beide
// Verfahren müssen stimmen; die Adresse bleibt, Guthaben ziehen nicht um.
//
// Regeln (ab PQActivationHeight):
//
//  1. TxPQKey hinterlegt zu einem Konto einen ML-DSA-65-Schlüssel (Payload =
//     der öffentliche Schlüssel, 1952 Byte). Die erste Hinterlegung ist mit
//     secp256k1 UND dem neuen Schlüssel unterschrieben (Besitznachweis) und
//     gebührenfrei; das Konto muss Guthaben oder Stake haben. Ein späterer
//     Wechsel kostet PQKeyChangeFee (sonst ließen sich Blöcke kostenlos mit
//     5-kB-Transaktionen füllen).
//  2. Hat ein Konto einen Schlüssel, braucht JEDE seiner Transaktionen beide
//     Unterschriften: Signature = secp256k1 (65 Byte) || ML-DSA-65 (3309 Byte).
//     Auch ein Schlüsselwechsel (erneutes TxPQKey) – mit dem ALTEN Schlüssel.
//  3. Hat der Proposer eines Blocks einen Schlüssel (Stand vor dem Block),
//     trägt der Block eine zweite Unterschrift: Commit[1] = ML-DSA-65 über
//     den Header-Hash.
//  4. Ein Double-Sign-Beweis (TxSlash) gegen einen Validator mit Schlüssel
//     braucht zu beiden Headern auch die ML-DSA-Unterschrift. Sonst könnte,
//     wer secp256k1 bricht, jedem Validator den Stake wegnehmen.
//
// Solange kein Konto einen Schlüssel hinterlegt hat, ändert sich weder die
// State-Wurzel noch die Gültigkeit irgendeiner Transaktion: Die Kette läuft
// bis zum ersten TxPQKey unverändert weiter. Konten ohne Schlüssel bleiben
// benutzbar, sind aber so angreifbar wie zuvor – darum hinterlegt jede Wallet
// ihren Schlüssel selbsttätig.
//
// Der ML-DSA-Schlüssel darf NICHT aus dem secp256k1-Schlüssel abgeleitet sein
// (der wäre bei einem Bruch der Kurve bekannt), sondern aus den Seed-Wörtern.

import (
	"bytes"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"math/big"
	"sort"

	"github.com/fundus/node/internal/mldsa"
)

// PQActivationHeight: Ab dieser Blockhöhe gilt TxPQKey. Variable nur für Tests.
var PQActivationHeight uint64 = 1_000_000

const (
	TxPQKey TxType = 0x50 // ML-DSA-65-Schlüssel zum Konto hinterlegen/wechseln

	secpSigLen   = 65
	PQPubKeyLen  = 1952 // ML-DSA-65
	PQSigLen     = 3309
	pqCtxTx      = "fundus-tx-v1"
	pqCtxBlock   = "fundus-block-v1"
	hybridSigLen = secpSigLen + PQSigLen
)

// PQKeyChangeFee: Gebühr für den Wechsel eines hinterlegten Schlüssels (1 FND).
func PQKeyChangeFee() *big.Int { return big.NewInt(UFNDPerFND) }

// PQPrivateKey ist ein ML-DSA-65-Schlüssel.
type PQPrivateKey = mldsa.PrivateKey

// NewPQKey leitet den ML-DSA-65-Schlüssel aus 32 Byte Seed ab.
func NewPQKey(seed []byte) (*PQPrivateKey, error) {
	if len(seed) != 32 {
		return nil, errors.New("chain: PQ-Seed muss 32 Bytes sein")
	}
	return mldsa.NewPrivateKey65(seed)
}

// PQSigner liefert zu einer Adresse den ML-DSA-Schlüssel, mit dem deren
// Transaktionen zusätzlich zu unterschreiben sind – oder nil. Der Node setzt
// das (Schlüssel der angemeldeten Wallets, sofern auf der Chain hinterlegt
// oder die Hinterlegung unterwegs ist). SignTransaction fragt hier nach.
var PQSigner func(addr Address) *PQPrivateKey

// pqSignTx hängt die ML-DSA-Unterschrift an eine secp-signierte Transaktion.
func pqSignTx(tx *Transaction, key *PQPrivateKey) error {
	if len(tx.Signature) != secpSigLen {
		return errors.New("chain: PQ-Unterschrift braucht zuerst die secp256k1-Unterschrift")
	}
	sig, err := mldsa.Sign(key, tx.signingBytes(), pqCtxTx)
	if err != nil {
		return err
	}
	tx.Signature = append(tx.Signature, sig...)
	return nil
}

// verifyPQTx prüft den ML-DSA-Teil der Unterschrift gegen pub (1952 Byte).
func verifyPQTx(tx *Transaction, pub []byte) error {
	if len(tx.Signature) != hybridSigLen {
		return errors.New("chain: Konto verlangt die zusätzliche ML-DSA-Unterschrift")
	}
	pk, err := mldsa.NewPublicKey65(pub)
	if err != nil {
		return err
	}
	if err := mldsa.Verify(pk, tx.signingBytes(), tx.Signature[secpSigLen:], pqCtxTx); err != nil {
		return errors.New("chain: ML-DSA-Unterschrift ungültig")
	}
	return nil
}

// BuildSignedPQKey baut die Hinterlegung des ML-DSA-Schlüssels. alt ist der
// bisher hinterlegte Schlüssel (nil bei der ersten Hinterlegung): Unterschrieben
// wird mit secp256k1 und – erstmalig – dem neuen, beim Wechsel dem alten.
func BuildSignedPQKey(priv *ecdsa.PrivateKey, neu, alt *PQPrivateKey, nonce uint64) (*Transaction, error) {
	if priv == nil || neu == nil {
		return nil, errors.New("chain: kein Schlüssel")
	}
	tx := &Transaction{Type: TxPQKey, Nonce: nonce, Fee: newZero(), Payload: neu.PublicKey().Bytes()}
	if alt != nil {
		tx.Fee = PQKeyChangeFee()
	}
	if err := signSecp(tx, priv); err != nil {
		return nil, err
	}
	mit := neu
	if alt != nil {
		mit = alt
	}
	if err := pqSignTx(tx, mit); err != nil {
		return nil, err
	}
	return tx, nil
}

// PQKey liefert den hinterlegten ML-DSA-Schlüssel eines Kontos (Kopie) oder nil.
func (s *State) PQKey(a Address) []byte {
	if k := s.pqKeys[a]; k != nil {
		return append([]byte(nil), k...)
	}
	return nil
}

// applyPQKey: validate-then-mutate. Die secp256k1-Unterschrift ist bereits
// geprüft; bei vorhandenem Schlüssel auch die ML-DSA-Unterschrift (mit dem
// alten Schlüssel).
func (s *State) applyPQKey(tx *Transaction, feeCollector, producer Address, height uint64) error {
	if height < PQActivationHeight {
		return fmt.Errorf("chain: pq_key erst ab Block %d", PQActivationHeight)
	}
	if len(tx.Payload) != PQPubKeyLen {
		return errors.New("chain: pq_key: Schlüssel muss 1952 Bytes haben (ML-DSA-65)")
	}
	if _, err := mldsa.NewPublicKey65(tx.Payload); err != nil {
		return errors.New("chain: pq_key: Schlüssel ungültig")
	}
	alt := s.pqKeys[tx.From]
	fee := newZero()
	if alt != nil {
		fee = PQKeyChangeFee()
	}
	if (tx.Fee == nil && fee.Sign() != 0) || (tx.Fee != nil && tx.Fee.Cmp(fee) != 0) {
		return fmt.Errorf("chain: pq_key: Gebühr muss %s uFND sein (erste Hinterlegung frei, Wechsel 1 FND)", fee.String())
	}
	if alt == nil {
		// Erste Hinterlegung: Besitznachweis mit dem neuen Schlüssel.
		if err := verifyPQTx(tx, tx.Payload); err != nil {
			return err
		}
	} else if bytes.Equal(alt, tx.Payload) {
		return errors.New("chain: pq_key: dieser Schlüssel ist bereits hinterlegt")
	}
	// Nur Konten, die es gibt (Guthaben oder Stake) – sonst ließe sich der
	// State gebührenfrei mit Schlüsseln füllen.
	acc, ok := s.accounts[tx.From]
	hatWert := ok && acc.Balance != nil && acc.Balance.Sign() > 0
	if st := s.stakes[tx.From]; st != nil && (st.Amount.Sign() > 0 || st.Unbonding.Sign() > 0) {
		hatWert = true
	}
	// R958: Gründungs-Validatoren immer – ihre Blöcke sollen auch dann doppelt
	// unterschrieben sein, wenn die Node-Wallet gerade leer ist.
	if !hatWert && isFoundingValidator(tx.From) {
		hatWert = true
	}
	if !hatWert {
		return errors.New("chain: pq_key: Konto ohne Guthaben oder Stake")
	}
	if acc == nil {
		acc = s.getOrCreate(tx.From)
	}
	if acc.Nonce != tx.Nonce {
		return fmt.Errorf("chain: falsche Nonce (erwartet %d, war %d)", acc.Nonce, tx.Nonce)
	}
	if fee.Sign() > 0 {
		if acc.Balance == nil || acc.Balance.Cmp(fee) < 0 {
			return errors.New("chain: pq_key: Guthaben deckt die Gebühr für den Schlüsselwechsel nicht")
		}
		acc.Balance.Sub(acc.Balance, fee)
		s.creditFee(fee, feeCollector, producer)
	}
	acc.Nonce++
	if s.pqKeys == nil {
		s.pqKeys = make(map[Address][]byte)
	}
	s.pqKeys[tx.From] = append([]byte(nil), tx.Payload...)
	return nil
}

// pqRoot: Merkle-Wurzel der hinterlegten Schlüssel (Adresse → Hash des
// Schlüssels). Fließt nur in die State-Wurzel ein, wenn es Schlüssel gibt.
func (s *State) pqRoot() [32]byte {
	addrs := make([]Address, 0, len(s.pqKeys))
	for a := range s.pqKeys {
		addrs = append(addrs, a)
	}
	sort.Slice(addrs, func(i, j int) bool { return bytes.Compare(addrs[i][:], addrs[j][:]) < 0 })
	leaves := make([][32]byte, len(addrs))
	for i, a := range addrs {
		h := chainHash(s.pqKeys[a])
		leaves[i] = hashLeaf(a[:], h[:])
	}
	return merkleRoot(leaves, "fundus-empty-pq")
}

// ── Blöcke ───────────────────────────────────────────────────────────────────

// pqSignBlock hängt die ML-DSA-Unterschrift des Proposers an (Commit[1]).
func pqSignBlock(blk *Block, key *PQPrivateKey) error {
	if len(blk.Commit) != 1 {
		return errors.New("chain: Block braucht zuerst die secp256k1-Unterschrift")
	}
	h := blk.Header.Hash()
	sig, err := mldsa.Sign(key, h[:], pqCtxBlock)
	if err != nil {
		return err
	}
	blk.Commit = append(blk.Commit, sig)
	return nil
}

// verifyPQBlock: Hat der Proposer einen Schlüssel hinterlegt (pub != nil),
// muss Commit[1] eine gültige ML-DSA-Unterschrift über den Header-Hash sein.
func verifyPQBlock(blk *Block, pub []byte) error {
	if pub == nil {
		return nil
	}
	if len(blk.Commit) < 2 || len(blk.Commit[1]) != PQSigLen {
		return errors.New("chain: Block ohne ML-DSA-Unterschrift des Proposers")
	}
	pk, err := mldsa.NewPublicKey65(pub)
	if err != nil {
		return err
	}
	h := blk.Header.Hash()
	if err := mldsa.Verify(pk, h[:], blk.Commit[1], pqCtxBlock); err != nil {
		return errors.New("chain: ML-DSA-Unterschrift des Blocks ungültig")
	}
	return nil
}

// verifySlashPQ (Regel 4): ML-DSA-Unterschriften beider Header des Beweises.
func verifySlashPQ(ev *SlashEvidence, pub []byte) error {
	for _, x := range []struct{ header, sig []byte }{{ev.HeaderA, ev.PQSigA}, {ev.HeaderB, ev.PQSigB}} {
		blk, err := blockFromHeaderSig(x.header, x.sig)
		if err != nil {
			return err
		}
		blk.Commit = [][]byte{nil, x.sig}
		if err := verifyPQBlock(blk, pub); err != nil {
			return fmt.Errorf("slash: Validator hat einen ML-DSA-Schlüssel – der Beweis braucht beide ML-DSA-Unterschriften (%v)", err)
		}
	}
	return nil
}

// SetPQSignKey hinterlegt den ML-DSA-Schlüssel dieses Nodes für eigene Blöcke.
func (bc *Blockchain) SetPQSignKey(k *PQPrivateKey) {
	bc.mu.Lock()
	bc.pqSignKey = k
	bc.mu.Unlock()
}

// PQKey liefert den auf der Chain hinterlegten ML-DSA-Schlüssel eines Kontos.
func (bc *Blockchain) PQKey(a Address) []byte {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	return bc.state.PQKey(a)
}

// PQKeyCount: Zahl der Konten mit hinterlegtem Schlüssel.
func (bc *Blockchain) PQKeyCount() int {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	return len(bc.state.pqKeys)
}
