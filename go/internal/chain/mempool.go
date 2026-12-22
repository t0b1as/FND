package chain

import (
	"errors"
	"sync"
	"time"
)

// Mempool sammelt validierte, noch nicht in einem Block enthaltene
// Transaktionen. Phase 2: einfache FIFO-Sammlung mit Dedup nach Tx-Hash.
// Phase 3 ergänzt Gebühren-Priorisierung bei der Block-Auswahl.
type Mempool struct {
	mu   sync.Mutex
	txs  []*Transaction
	seen map[[32]byte]bool
	max  int
	// R991: Grenzen, damit niemand den Speicher mit wertlosen Transaktionen füllt.
	info map[[32]byte]txInfo
	je   map[Address]int // wartende je Absender
	leer int             // wartende von Konten ohne Guthaben und Vorgeschichte
}

type txInfo struct {
	seit time.Time
	von  Address
	leer bool
}

const (
	mempoolJeAbsender = 300           // wartende Transaktionen je Konto
	mempoolLeere      = 1000          // Plätze für unbekannte Konten insgesamt
	mempoolVerfall    = 6 * time.Hour // so lange bleibt eine nicht eingebaute liegen
)

// NewMempool erzeugt einen Mempool mit Kapazitätsgrenze.
func NewMempool(max int) *Mempool {
	if max <= 0 {
		max = 10000
	}
	return &Mempool{seen: make(map[[32]byte]bool), max: max, info: map[[32]byte]txInfo{}, je: map[Address]int{}}
}

// Add prüft die Signatur und legt die Tx ab (Dedup nach Hash). Die volle
// State-Validierung (Nonce, Guthaben) erfolgt erst bei der Block-Anwendung;
// hier nur die billige Signaturprüfung als Spam-/Müll-Filter.
func (m *Mempool) Add(tx *Transaction) error { return m.aufnehmen(tx, false) }

// AddAusNetz nimmt eine Transaktion von einem anderen Node an. leeresKonto:
// Der Absender hat weder Guthaben noch je etwas gesendet – solche Konten kosten
// nichts, deshalb teilen sie sich wenige Plätze (R991).
func (m *Mempool) AddAusNetz(tx *Transaction, leeresKonto bool) error {
	return m.aufnehmen(tx, leeresKonto)
}

func (m *Mempool) aufnehmen(tx *Transaction, leer bool) error {
	// TxStorageReward (Mint) darf NIEMALS über den Mempool eingereicht werden.
	// Dieser Tx-Typ wird ausschließlich vom Block-Produzenten beim Blockbau aus
	// den lokal gesammelten Quittungen erzeugt. Würde der Mempool ihn annehmen,
	// könnte ein Angreifer einen selbstgebauten Reward-Tx einschleusen, der beim
	// nächsten Block zusätzlich angewendet wird. Die Quittungs-Verifikation in
	// applyStorageReward fängt gefälschte Quittungen zwar ab, aber wir lehnen den
	// Tx-Typ hier grundsätzlich ab (Defense in Depth).
	if tx.Type == TxStorageReward {
		return errors.New("mempool: Storage-Reward kann nicht eingereicht werden (nur Produzent)")
	}
	if err := tx.VerifySignature(); err != nil {
		return err
	}
	h := tx.Hash()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seen[h] {
		return errors.New("mempool: Transaktion bereits bekannt")
	}
	m.verfallenLocked(time.Now())
	if len(m.txs) >= m.max {
		return errors.New("mempool: voll")
	}
	if m.je[tx.From] >= mempoolJeAbsender {
		return errors.New("mempool: zu viele wartende Transaktionen dieses Kontos")
	}
	if leer && m.leer >= mempoolLeere {
		return errors.New("mempool: zu viele Transaktionen unbekannter Konten")
	}
	m.seen[h] = true
	m.txs = append(m.txs, tx)
	m.info[h] = txInfo{seit: time.Now(), von: tx.From, leer: leer}
	m.je[tx.From]++
	if leer {
		m.leer++
	}
	return nil
}

// abmeldenLocked nimmt eine Transaktion aus der Zählung.
func (m *Mempool) abmeldenLocked(h [32]byte) {
	i, ok := m.info[h]
	if !ok {
		return
	}
	delete(m.info, h)
	if m.je[i.von]--; m.je[i.von] <= 0 {
		delete(m.je, i.von)
	}
	if i.leer {
		m.leer--
	}
}

// verfallenLocked entfernt Transaktionen, die niemand einbauen konnte. Ihr Hash
// wird vergessen: Wer sie noch braucht, kann sie erneut einreichen.
func (m *Mempool) verfallenLocked(jetzt time.Time) {
	// Aufnahme geschieht in zeitlicher Folge: Ist die erste frisch, sind es alle.
	if len(m.txs) == 0 || jetzt.Sub(m.info[m.txs[0].Hash()].seit) < mempoolVerfall {
		return
	}
	keep := m.txs[:0]
	for _, tx := range m.txs {
		h := tx.Hash()
		if jetzt.Sub(m.info[h].seit) >= mempoolVerfall {
			m.abmeldenLocked(h)
			delete(m.seen, h)
			continue
		}
		keep = append(keep, tx)
	}
	for i := len(keep); i < len(m.txs); i++ {
		m.txs[i] = nil
	}
	m.txs = keep
}

// Take entnimmt bis zu n Transaktionen (für die Block-Produktion) und entfernt
// sie aus dem Pool.
func (m *Mempool) Take(n int) []*Transaction {
	m.mu.Lock()
	defer m.mu.Unlock()
	if n <= 0 || n > len(m.txs) {
		n = len(m.txs)
	}
	out := make([]*Transaction, n)
	copy(out, m.txs[:n])
	rest := m.txs[n:]
	m.txs = make([]*Transaction, len(rest))
	copy(m.txs, rest)
	for _, tx := range out {
		h := tx.Hash()
		m.abmeldenLocked(h)
		delete(m.seen, h)
	}
	return out
}

// Len liefert die Anzahl wartender Transaktionen.
func (m *Mempool) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.txs)
}

// Pending liefert eine Kopie der wartenden Transaktionen (für erneutes Verteilen).
func (m *Mempool) Pending() []*Transaction {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Transaction, len(m.txs))
	copy(out, m.txs)
	return out
}

// RemoveHashes entfernt Transaktionen mit den angegebenen Hashes (z.B. bereits
// in einem fremden Block enthalten). Ihr Hash bleibt in seen – sie werden also
// nicht erneut angenommen. Bewusst OHNE Rückruf in die Chain unter dem
// Mempool-Lock (Lock-Reihenfolge Chain→Mempool beim Blockbau).
func (m *Mempool) RemoveHashes(drop map[[32]byte]bool) int {
	if len(drop) == 0 {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	keep := m.txs[:0]
	n := 0
	for _, tx := range m.txs {
		if h := tx.Hash(); drop[h] {
			m.abmeldenLocked(h)
			n++
			continue
		}
		keep = append(keep, tx)
	}
	for i := len(keep); i < len(m.txs); i++ {
		m.txs[i] = nil // Referenzen freigeben
	}
	m.txs = keep
	return n
}
