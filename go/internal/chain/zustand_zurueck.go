package chain

// R989: Scheitert ein Block, NACHDEM er den Zustand schon verändert hat
// (Transaktion ungültig, state_root falsch, Datenträger voll), stand der
// Zustand bisher zwischen zwei Blöcken: Jeder weitere Block wurde mit
// „state_root stimmt nicht“ abgelehnt, bis jemand den Node neu startete.

// zustandAngefasst umhüllt Fehler, bei denen der Zustand bereits verändert ist.
type zustandAngefasst struct{ error }

func (z zustandAngefasst) Unwrap() error { return z.error }

// zustandZurueck stellt den Zustand des aktuellen Kopfes wieder her – aus dem
// jüngsten Abbild plus den Blöcken danach (höchstens SnapshotInterval).
// Muss unter bc.mu laufen.
func (bc *Blockchain) zustandZurueck() {
	if bc.state == nil {
		return
	}
	_ = bc.load() // nicht lesbar: beim nächsten Start wird neu aufgebaut
}
