package chain

// Beteiligung: Wer hat die letzten Blöcke gebaut? (R994)
type Beteiligung struct {
	Selbst      Address
	Validatoren []Address
	Bloecke     map[Address]int // je Erzeuger im betrachteten Abschnitt
	Anzahl      int
	SeitSek     int64 // Zeitspanne des Abschnitts
	KopfZeit    int64
}

// BeteiligungLetzte wertet die letzten n Blöcke aus.
func (bc *Blockchain) BeteiligungLetzte(n int) Beteiligung {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	b := Beteiligung{Selbst: bc.proposer, Bloecke: map[Address]int{}}
	if bc.valSet != nil {
		b.Validatoren = bc.valSet.List()
	}
	if bc.head != nil {
		b.KopfZeit = int64(bc.head.Timestamp)
	}
	for h := bc.height; h > 0 && b.Anzahl < n; h-- {
		blk, err := bc.loadBlock(h)
		if err != nil {
			break
		}
		b.Bloecke[blk.Header.Proposer]++
		b.Anzahl++
		b.SeitSek = b.KopfZeit - int64(blk.Header.Timestamp)
	}
	return b
}

// ValidatorAdresse: Adresse, mit der dieser Node Blöcke baut ("" = keine).
func (bc *Blockchain) ValidatorAdresse() string {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	if bc.signKey == nil {
		return ""
	}
	return bc.proposer.Hex()
}
