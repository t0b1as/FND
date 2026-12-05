package api

import (
	"bytes"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/fundus/node/internal/chain"
	"github.com/fundus/node/internal/identity"
	"go.uber.org/zap"
)

// TestPQSchluesselbundR957: Wallet einer Sitzung → Schlüssel wird ab der
// Aktivierung selbsttätig hinterlegt, danach unterschreibt jede Transaktion
// doppelt; ein zweiter Node folgt der Kette.
func TestPQSchluesselbundR957(t *testing.T) {
	altH, altG := chain.PQActivationHeight, chain.FoundingValidators
	chain.PQActivationHeight = 2
	defer func() {
		chain.PQActivationHeight, chain.FoundingValidators, chain.PQSigner = altH, altG, nil
		pqMu.Lock()
		pqRing = map[chain.Address]*pqEintrag{}
		pqMu.Unlock()
	}()

	nodeKey, _ := crypto.GenerateKey()
	nodeAddr := chain.PubkeyToAddress(&nodeKey.PublicKey)
	id := testIdent(t, "about")
	nutzerKey, _ := crypto.GenerateKey()
	worte := strings.Fields("abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about")
	seed, err := identity.DerivePQSeed(worte)
	if err != nil {
		t.Fatal(err)
	}
	// Der ML-DSA-Seed hängt an den Wörtern, nicht am secp256k1-Schlüssel.
	if s2, _ := identity.DerivePQSeed(append([]string{" "}, worte...)); !bytes.Equal(seed, s2) || bytes.Equal(seed, crypto.FromECDSA(nutzerKey)) {
		t.Fatal("Seed-Ableitung")
	}
	id.SetChainKeyPQ(nutzerKey, seed)
	nutzer := chain.PubkeyToAddress(&nutzerKey.PublicKey)

	var fc, to chain.Address
	fc[0], to[0] = 0xAB, 0x42
	fnd := func(n int64) *big.Int { return new(big.Int).Mul(big.NewInt(n), big.NewInt(chain.UFNDPerFND)) }
	g, _ := chain.NewGenesis(fc, []chain.GenesisAccount{{Address: nodeAddr, Balance: fnd(100)}, {Address: nutzer, Balance: fnd(100)}}, chain.GenesisTimestamp)
	chain.FoundingValidators = []string{nodeAddr.Hex()}
	vs, _ := chain.NewValidatorSet([]chain.Address{nodeAddr})
	var noHash [32]byte
	bc, err := chain.NewBlockchain(t.TempDir(), nodeAddr, g, noHash)
	if err != nil {
		t.Fatal(err)
	}
	defer bc.Close()
	bc.SetConsensus(vs, nodeKey)
	bcB, err := chain.NewBlockchain(t.TempDir(), fc, g, noHash)
	if err != nil {
		t.Fatal(err)
	}
	defer bcB.Close()
	bcB.SetConsensus(vs, nil)

	mp := chain.NewMempool(100)
	s := &Server{log: zap.NewNop()}
	s.chain, s.mempool = bc, mp
	chain.PQSigner = s.pqSigner
	nodeSeed := bytes.Repeat([]byte{3}, 32)
	nodePQ, _ := chain.NewPQKey(nodeSeed)
	bc.SetPQSignKey(nodePQ)
	SetNodePQ(nodeKey, nodeSeed)
	s.pqMerken(id)

	block := func() *chain.Block {
		blk, err := bc.ProduceBlock(mp.Take(0), uint64(time.Now().Unix()))
		if err != nil {
			t.Fatalf("Block: %v", err)
		}
		return blk
	}
	senden := func() *chain.Transaction {
		_, n := bc.AccountInfo(nutzer)
		tx, err := chain.BuildSignedTransfer(nutzerKey, to, fnd(1), n)
		if err != nil {
			t.Fatal(err)
		}
		if err := mp.Add(tx); err != nil {
			t.Fatal(err)
		}
		return tx
	}
	// Block 1: vor der Aktivierung – nichts wird hinterlegt, einfache Unterschrift.
	s.pqHinterlegen()
	if mp.Len() != 0 {
		t.Fatal("vor der Aktivierung hinterlegt")
	}
	if tx := senden(); len(tx.Signature) != 65 {
		t.Fatal("vor der Aktivierung doppelt unterschrieben")
	}
	block()
	// Ab Block 2 (Aktivierung): Beide Wallets hinterlegen; der Node ist
	// Proposer und baut die Blöcke sofort.
	s.pqHinterlegen()
	if bc.PQKeyCount() != 2 || mp.Len() != 0 {
		t.Fatalf("hinterlegt: %d, im Mempool: %d", bc.PQKeyCount(), mp.Len())
	}
	hoehe := bc.Height()
	s.pqHinterlegen() // kein zweites Mal
	if bc.Height() != hoehe || mp.Len() != 0 {
		t.Fatal("doppelt eingereicht")
	}
	// Block 3: Überweisung doppelt unterschrieben, Block doppelt unterschrieben.
	if tx := senden(); len(tx.Signature) != 65+chain.PQSigLen {
		t.Fatal("nach der Hinterlegung nur einfach unterschrieben")
	}
	if b := block(); len(b.Transactions) != 1 || len(b.Commit) != 2 {
		t.Fatalf("Block nach der Hinterlegung: %d Transaktionen, %d Unterschriften", len(b.Transactions), len(b.Commit))
	}
	s.pqHinterlegen()
	if mp.Len() != 0 {
		t.Fatal("erneut hinterlegt, obwohl auf der Chain")
	}
	for h := uint64(1); h <= bc.Height(); h++ {
		raw, _ := bc.ExportBlockJSON(h)
		if err := bcB.ImportBlockJSON(raw); err != nil {
			t.Fatalf("zweiter Node, Block %d: %v", h, err)
		}
	}
	if bc.HeadHash() != bcB.HeadHash() {
		t.Fatal("Nodes weichen ab")
	}
	// Sitzungsablage trägt den Seed.
	id2, err := identity.FromSessionSecret(id.ExportSessionSecret())
	if err != nil || !bytes.Equal(id2.PQSeed(), seed) {
		t.Fatal("Seed fehlt nach Wiederherstellung der Sitzung")
	}
}
