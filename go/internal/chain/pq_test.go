package chain

import (
	"bytes"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/crypto"
)

// TestPQHybridR957: zwei Nodes über die Aktivierung hinweg – Hinterlegung,
// Pflicht zur doppelten Unterschrift (Transaktionen und Blöcke), Abbild und
// Neustart.
func TestPQHybridR957(t *testing.T) {
	alt := PQActivationHeight
	PQActivationHeight = 3
	defer func() { PQActivationHeight = alt; PQSigner = nil }()

	var fc, to Address
	fc[0], to[0] = 0xAB, 0x42
	var noHash [32]byte
	priv, _ := crypto.GenerateKey()
	from := PubkeyToAddress(&priv.PublicKey)
	allocs := []GenesisAccount{
		{Address: fc, Balance: GenesisSupply()},
		{Address: from, Balance: new(big.Int).Mul(big.NewInt(1000), big.NewInt(UFNDPerFND))},
	}
	g := &Block{Header: BlockHeader{Height: 0, Timestamp: GenesisTimestamp, FeeCollector: fc, TxRoot: txRoot(nil)}, GenesisAllocs: allocs}
	st := NewState()
	for _, a := range allocs {
		st.Credit(a.Address, a.Balance)
	}
	g.Header.StateRoot = st.Root()
	gruender := FoundingValidators
	FoundingValidators = []string{from.Hex()}
	defer func() { FoundingValidators = gruender }()
	vs, _ := NewValidatorSet([]Address{from})

	dirA, dirB := t.TempDir(), t.TempDir()
	bcA, err := NewBlockchain(dirA, from, g, noHash)
	if err != nil {
		t.Fatal(err)
	}
	defer bcA.Close()
	bcA.SetConsensus(vs, priv)
	bcB, err := NewBlockchain(dirB, fc, g, noHash)
	if err != nil {
		t.Fatal(err)
	}
	bcB.SetConsensus(vs, nil)

	seed := bytes.Repeat([]byte{7}, 32)
	pq, err := NewPQKey(seed)
	if err != nil {
		t.Fatal(err)
	}
	fremd, _ := NewPQKey(bytes.Repeat([]byte{9}, 32))
	zeit := GenesisTimestamp
	block := func(txs ...*Transaction) (*Block, error) {
		zeit++
		return bcA.ProduceBlock(txs, zeit)
	}
	nonce := func() uint64 { _, n := bcA.AccountInfo(from); return n }
	amt := big.NewInt(UFNDPerFND)

	// Vor der Aktivierung: Hinterlegung wird nicht angenommen, Wurzel wie bisher.
	reg, _ := BuildSignedPQKey(priv, pq, nil, nonce())
	if _, err := block(reg); err == nil {
		t.Fatal("pq_key vor der Aktivierung angenommen")
	}
	tx, _ := BuildSignedTransfer(priv, to, amt, nonce())
	if _, err := block(tx); err != nil {
		t.Fatal(err)
	}
	tx, _ = BuildSignedTransfer(priv, to, amt, nonce())
	if _, err := block(tx); err != nil {
		t.Fatal(err)
	}
	// Höhe 3 = Aktivierung. Hinterlegung mit fremdem Besitznachweis scheitert.
	falsch, _ := BuildSignedPQKey(priv, pq, nil, nonce())
	falsch.Signature = falsch.Signature[:secpSigLen]
	_ = pqSignTx(falsch, fremd)
	if _, err := block(falsch); err == nil {
		t.Fatal("Hinterlegung ohne Besitznachweis angenommen")
	}
	reg, _ = BuildSignedPQKey(priv, pq, nil, nonce())
	b3, err := block(reg)
	if err != nil {
		t.Fatal(err)
	}
	if len(b3.Commit) != 1 || !bytes.Equal(bcA.PQKey(from), pq.PublicKey().Bytes()) {
		t.Fatal("Schlüssel nicht hinterlegt oder Block 3 schon doppelt signiert")
	}
	// Ab jetzt: nur secp256k1 reicht nicht mehr.
	tx, _ = BuildSignedTransfer(priv, to, amt, nonce())
	if _, err := block(tx); err == nil {
		t.Fatal("Transaktion ohne ML-DSA-Unterschrift angenommen")
	}
	// … und der Block braucht die zweite Unterschrift: ohne Schlüssel kein Block.
	bcA.SetPQSignKey(pq)
	if _, err := block(tx); err == nil {
		t.Fatal("Transaktion ohne ML-DSA-Unterschrift angenommen (2)")
	}
	// Fremder ML-DSA-Schlüssel reicht auch nicht.
	_ = pqSignTx(tx, fremd)
	if _, err := block(tx); err == nil {
		t.Fatal("fremde ML-DSA-Unterschrift angenommen")
	}
	// Mit Signierer: SignTransaction unterschreibt doppelt.
	PQSigner = func(a Address) *PQPrivateKey {
		if a == from {
			return pq
		}
		return nil
	}
	tx, _ = BuildSignedTransfer(priv, to, amt, nonce())
	if len(tx.Signature) != hybridSigLen {
		t.Fatal("keine Hybrid-Unterschrift")
	}
	b4, err := block(tx)
	if err != nil {
		t.Fatal(err)
	}
	if len(b4.Commit) != 2 {
		t.Fatal("Block 4 ohne ML-DSA-Unterschrift")
	}
	// Schlüsselwechsel: nur mit dem alten Schlüssel.
	neu, _ := NewPQKey(bytes.Repeat([]byte{11}, 32))
	PQSigner = nil
	wechsel, _ := BuildSignedPQKey(priv, neu, neu, nonce())
	if _, err := block(wechsel); err == nil {
		t.Fatal("Schlüsselwechsel ohne alten Schlüssel angenommen")
	}
	wechsel, _ = BuildSignedPQKey(priv, neu, pq, nonce())
	if _, err := block(wechsel); err != nil {
		t.Fatal(err)
	}
	bcA.SetPQSignKey(neu)
	PQSigner = func(a Address) *PQPrivateKey { return neu }
	tx, _ = BuildSignedTransfer(priv, to, amt, nonce())
	if _, err := block(tx); err != nil {
		t.Fatal(err)
	}

	// Node B folgt – und weist einen Block ohne zweite Unterschrift zurück.
	for h := uint64(1); h <= bcA.Height(); h++ {
		blk, err := bcA.GetBlock(h)
		if err != nil {
			t.Fatal(err)
		}
		if h == 4 {
			ohne := *blk
			ohne.Commit = blk.Commit[:1]
			if bcB.ImportBlock(&ohne) == nil {
				t.Fatal("Block ohne ML-DSA-Unterschrift importiert")
			}
			gef := *blk
			gef.Commit = [][]byte{blk.Commit[0], append([]byte(nil), blk.Commit[1]...)}
			gef.Commit[1][100] ^= 1
			if bcB.ImportBlock(&gef) == nil {
				t.Fatal("Block mit verfälschter ML-DSA-Unterschrift importiert")
			}
		}
		raw, _ := bcA.ExportBlockJSON(h)
		if err := bcB.ImportBlockJSON(raw); err != nil {
			t.Fatalf("Import %d: %v", h, err)
		}
	}
	if bcA.HeadHash() != bcB.HeadHash() || !bytes.Equal(bcB.PQKey(from), neu.PublicKey().Bytes()) || bcB.PQKeyCount() != 1 {
		t.Fatal("Nodes weichen ab")
	}
	// Abbild und Neustart: Schlüssel und Wurzel bleiben.
	if err := bcB.WriteSnapshot(); err != nil {
		t.Fatal(err)
	}
	kopf := bcB.HeadHash()
	bcB.Close()
	bcB2, err := NewBlockchain(dirB, fc, g, noHash)
	if err != nil {
		t.Fatal(err)
	}
	defer bcB2.Close()
	if bcB2.HeadHash() != kopf || !bytes.Equal(bcB2.PQKey(from), neu.PublicKey().Bytes()) {
		t.Fatal("nach Neustart weicht der Zustand ab")
	}
	// Binärform des Blocks trägt beide Unterschriften.
	blk, _ := bcA.GetBlock(4)
	dec, err := decodeBlockBinary(encodeBlockBinary(blk))
	if err != nil || len(dec.Commit) != 2 || len(dec.Transactions[0].Signature) != hybridSigLen {
		t.Fatal("Binärform verliert die ML-DSA-Unterschrift")
	}
}

// TestPQRootUnveraendertR957: Ohne hinterlegte Schlüssel ist die State-Wurzel
// dieselbe wie vor R957 – die Kette läuft bis zur ersten Hinterlegung gleich.
func TestPQRootUnveraendertR957(t *testing.T) {
	st := NewState()
	var a Address
	a[0] = 1
	st.Credit(a, big.NewInt(5))
	vorher := st.Root()
	st.pqKeys = nil
	if st.Root() != vorher {
		t.Fatal("Wurzel hängt an der leeren Schlüsselliste")
	}
	st.pqKeys = map[Address][]byte{a: bytes.Repeat([]byte{1}, PQPubKeyLen)}
	if st.Root() == vorher {
		t.Fatal("Schlüssel fließt nicht in die Wurzel ein")
	}
}

// Regel 4: Ein Double-Sign-Beweis gegen einen Validator mit ML-DSA-Schlüssel
// braucht beide ML-DSA-Unterschriften – secp256k1 allein nimmt ihm den Stake nicht.
func TestPQSlashR957(t *testing.T) {
	st := NewState()
	priv, _ := crypto.GenerateKey()
	offender := PubkeyToAddress(&priv.PublicKey)
	stake := new(big.Int).Mul(big.NewInt(100), big.NewInt(UFNDPerFND))
	st.getOrCreateStake(offender).Amount = new(big.Int).Set(stake)
	pq, _ := NewPQKey(bytes.Repeat([]byte{5}, 32))
	fremd, _ := NewPQKey(bytes.Repeat([]byte{6}, 32))
	st.pqKeys[offender] = pq.PublicKey().Bytes()
	reporter := Address{0x99}
	st.getOrCreate(reporter).Balance = big.NewInt(UFNDPerFND)

	mk := func(mark byte, k *PQPrivateKey) ([]byte, []byte, []byte) {
		h := &BlockHeader{Height: 7}
		h.TxRoot[0] = mark
		blk := &Block{Header: *h}
		_ = SignBlock(blk, priv)
		if k == nil {
			return h.bytes(), blk.Commit[0], nil
		}
		if err := pqSignBlock(blk, k); err != nil {
			t.Fatal(err)
		}
		return h.bytes(), blk.Commit[0], blk.Commit[1]
	}
	versuch := func(k *PQPrivateKey, nonce uint64) error {
		ha, sa, pa := mk(1, k)
		hb, sb, pb := mk(2, k)
		ev := SlashEvidence{Height: 7, HeaderA: ha, SigA: sa, HeaderB: hb, SigB: sb, PQSigA: pa, PQSigB: pb}
		raw := encodeSlashPayload(&SlashPayload{Evidence: ev})
		back, err := decodeSlashPayload(raw)
		if err != nil || !bytes.Equal(back.Evidence.PQSigB, pb) || !bytes.Equal(back.Evidence.SigB, sb) {
			t.Fatal("Slash-Payload verliert Felder")
		}
		return st.applySlash(&Transaction{Type: TxSlash, From: reporter, Nonce: nonce, Fee: big.NewInt(0), Payload: raw}, Address{0xfe}, Address{}, 10)
	}
	if versuch(nil, 0) == nil {
		t.Fatal("Slash nur mit secp256k1 angenommen")
	}
	if versuch(fremd, 0) == nil {
		t.Fatal("Slash mit fremder ML-DSA-Unterschrift angenommen")
	}
	if st.Stake(offender).Cmp(stake) != 0 {
		t.Fatal("Stake trotz abgelehntem Beweis verändert")
	}
	if err := versuch(pq, 0); err != nil {
		t.Fatal("echter Beweis abgelehnt: ", err)
	}
	if st.Stake(offender).Sign() != 0 {
		t.Fatal("Stake nicht entzogen")
	}
}

// Schlüsselwechsel kostet 1 FND, die erste Hinterlegung nichts.
func TestPQKeyGebuehrR957(t *testing.T) {
	alt := PQActivationHeight
	PQActivationHeight = 1
	defer func() { PQActivationHeight = alt; PQSigner = nil }()
	PQSigner = nil
	st := NewState()
	priv, _ := crypto.GenerateKey()
	from := PubkeyToAddress(&priv.PublicKey)
	st.Credit(from, big.NewInt(3*UFNDPerFND))
	k1, _ := NewPQKey(bytes.Repeat([]byte{1}, 32))
	k2, _ := NewPQKey(bytes.Repeat([]byte{2}, 32))
	fc := Address{0xfe}
	tx, _ := BuildSignedPQKey(priv, k1, nil, 0)
	if err := st.ApplyTransaction(tx, fc, Address{}, 5); err != nil {
		t.Fatal(err)
	}
	if st.Balance(from).Cmp(big.NewInt(3*UFNDPerFND)) != 0 {
		t.Fatal("erste Hinterlegung kostet etwas")
	}
	frei, _ := BuildSignedPQKey(priv, k2, k1, 1)
	frei.Fee = big.NewInt(0)
	_ = signSecp(frei, priv)
	_ = pqSignTx(frei, k1)
	if st.ApplyTransaction(frei, fc, Address{}, 6) == nil {
		t.Fatal("Schlüsselwechsel ohne Gebühr angenommen")
	}
	tx, _ = BuildSignedPQKey(priv, k2, k1, 1)
	if err := st.ApplyTransaction(tx, fc, Address{}, 6); err != nil {
		t.Fatal(err)
	}
	if st.Balance(from).Cmp(big.NewInt(2*UFNDPerFND)) != 0 || st.Balance(fc).Cmp(big.NewInt(UFNDPerFND)) != 0 {
		t.Fatalf("Gebühr falsch verbucht: %s / %s", st.Balance(from), st.Balance(fc))
	}
	if !bytes.Equal(st.PQKey(from), k2.PublicKey().Bytes()) {
		t.Fatal("Schlüssel nicht gewechselt")
	}
}

// Gründungs-Validatoren dürfen ihren Schlüssel auch mit leerer Wallet hinterlegen.
func TestPQGruenderR958(t *testing.T) {
	alt, gr := PQActivationHeight, FoundingValidators
	PQActivationHeight = 1
	defer func() { PQActivationHeight, FoundingValidators = alt, gr; PQSigner = nil }()
	PQSigner = nil
	priv, _ := crypto.GenerateKey()
	from := PubkeyToAddress(&priv.PublicKey)
	k, _ := NewPQKey(bytes.Repeat([]byte{3}, 32))
	tx, _ := BuildSignedPQKey(priv, k, nil, 0)
	FoundingValidators = nil
	if NewState().ApplyTransaction(tx, Address{0xfe}, Address{}, 5) == nil {
		t.Fatal("leeres Konto durfte hinterlegen")
	}
	FoundingValidators = []string{from.Hex()}
	st := NewState()
	if err := st.ApplyTransaction(tx, Address{0xfe}, Address{}, 5); err != nil {
		t.Fatal(err)
	}
	if st.PQKey(from) == nil {
		t.Fatal("nicht hinterlegt")
	}
}
