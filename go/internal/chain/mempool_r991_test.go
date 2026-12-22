package chain

import (
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/crypto"
)

func TestMempoolGrenzenR991(t *testing.T) {
	m := NewMempool(5000)
	k, _ := crypto.GenerateKey()
	tx := func(n uint64) *Transaction {
		x, err := BuildSignedTransfer(k, Address{1}, big.NewInt(1), n)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	for i := uint64(0); i < mempoolJeAbsender; i++ {
		if err := m.Add(tx(i)); err != nil {
			t.Fatal(i, err)
		}
	}
	if m.Add(tx(9999)) == nil {
		t.Fatal("keine Grenze je Konto")
	}
	// Nach dem Einbau ist wieder Platz.
	m.RemoveHashes(map[[32]byte]bool{m.txs[0].Hash(): true})
	if err := m.Add(tx(9999)); err != nil {
		t.Fatal(err)
	}
	if n := len(m.Take(0)); n != mempoolJeAbsender || len(m.je) != 0 || len(m.info) != 0 {
		t.Fatalf("Zählung nach Entnahme: %d, %v, %d", n, m.je, len(m.info))
	}
	// Unbekannte Konten teilen sich die Plätze.
	m.leer = mempoolLeere
	if m.AddAusNetz(tx(1), true) == nil {
		t.Fatal("unbekanntes Konto trotz voller Plätze")
	}
	if err := m.AddAusNetz(tx(1), false); err != nil {
		t.Fatal("bekanntes Konto abgelehnt: ", err)
	}
	m.leer = 0
	// Verfall
	h := m.txs[0].Hash()
	i := m.info[h]
	i.seit = time.Now().Add(-mempoolVerfall - time.Minute)
	m.info[h] = i
	_ = m.Add(tx(2))
	if m.Len() != 1 || m.seen[h] {
		t.Fatal("alte Transaktion bleibt liegen")
	}
}
