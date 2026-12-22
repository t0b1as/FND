package storage

// R991: Welche Fassung eines Datensatzes gilt?
//
// Es gewinnt die neuere. Bis R990 war das Änderungsdatum dafür untauglich:
//   - Put setzte es immer auf „jetzt“, auch bei Datensätzen aus dem Netz. Eine
//     alte Kopie, die spät eintraf, galt damit als die neueste und verdrängte
//     auf anderen Nodes – auch beim Besitzer – die wirklich neue.
//   - Es war nicht mit unterschrieben: Eine alte, gültig unterschriebene
//     Fassung ließ sich mit neuem Datum wieder einspielen.
//   - Eine Fassung OHNE Unterschrift durfte eine unterschriebene ersetzen, wenn
//     sie nur denselben Besitzer nannte.
//
// Jetzt steht das Datum als Feld in den unterschriebenen Daten. Ältere Nodes
// stört das Feld nicht; sie reichen es unverändert weiter.

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/ipfs/go-datastore/query"
)

const standFeld = "_stand"

// unterschriebenerStand liest das mit unterschriebene Änderungsdatum.
func (r *Record) unterschriebenerStand() (time.Time, bool) {
	if r == nil || r.Data == nil || len(r.Signature) == 0 {
		return time.Time{}, false
	}
	t, _ := r.Data[standFeld].(string)
	n, err := strconv.ParseInt(t, 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}, false
	}
	return time.Unix(0, n).UTC(), true
}

// ZumUnterschreiben setzt das Änderungsdatum auf jetzt, nimmt es in die Daten
// auf und liefert die Bytes für die Unterschrift. Danach darf der Datensatz
// nicht mehr verändert werden.
func (r *Record) ZumUnterschreiben() []byte {
	r.UpdatedAt = time.Now().UTC()
	if r.Data == nil {
		r.Data = map[string]any{}
	}
	r.Data[standFeld] = strconv.FormatInt(r.UpdatedAt.UnixNano(), 10)
	return r.SigningBytes()
}

// SetSigner hinterlegt die Unterschrift dieses Nodes: Löschmarken eigener
// Datensätze werden damit unterschrieben. Vorher blieb die alte Unterschrift
// stehen, die zur Löschmarke nicht passt – andere Nodes verwarfen sie beim
// Abgleich, und wer bei der Löschung nicht verbunden war, behielt das Angebot.
func (s *Store) SetSigner(eigeneID string, fn func([]byte) ([]byte, error)) {
	s.mu.Lock()
	s.signerID, s.signer = eigeneID, fn
	s.mu.Unlock()
}

// unterschreiben erneuert die Unterschrift eines eigenen Datensatzes.
func (s *Store) unterschreiben(r *Record) bool {
	s.mu.RLock()
	id, fn := s.signerID, s.signer
	s.mu.RUnlock()
	if fn == nil || id == "" || r.OwnerID != id {
		return false
	}
	sig, err := fn(r.ZumUnterschreiben())
	if err != nil {
		return false
	}
	r.Signature = sig
	return true
}

// netzFassungAnnehmen entscheidet, ob eine Fassung aus dem Netz die vorhandene
// ersetzt. Unterschrift und Typ sind bereits geprüft. Setzt r.UpdatedAt auf das
// belegte Datum.
func netzFassungAnnehmen(r, da *Record, jetzt time.Time) bool {
	stand, belegt := r.unterschriebenerStand()
	if belegt {
		r.UpdatedAt = stand
	}
	// Daten aus der Zukunft würden jede spätere Änderung blockieren.
	if r.UpdatedAt.After(jetzt.Add(10 * time.Minute)) {
		r.UpdatedAt = jetzt
	}
	if da == nil {
		return true
	}
	if len(da.Signature) > 0 {
		if len(r.Signature) == 0 || (da.OwnerID != "" && da.OwnerID != r.OwnerID) {
			return false
		}
		_, daBelegt := da.unterschriebenerStand()
		if daBelegt && !belegt {
			return false // Fassung von vor R991: könnte eine alte sein
		}
		if belegt && !daBelegt {
			return true // erste Fassung mit belegtem Datum (das alte Datum taugt nichts)
		}
	}
	return r.UpdatedAt.After(da.UpdatedAt)
}

// StandNachtragen unterschreibt eigene Datensätze eines Typs neu, denen das
// belegte Datum noch fehlt (Bestand von vor R991, auch Löschmarken).
func (s *Store) StandNachtragen(rt RecordType) ([]*Record, error) {
	s.mu.RLock()
	id := s.signerID
	s.mu.RUnlock()
	if id == "" {
		return nil, nil
	}
	alle, err := s.listIncludingDeleted(rt)
	if err != nil {
		return nil, err
	}
	var neu []*Record
	for _, r := range alle {
		if r.OwnerID != id || len(r.Signature) == 0 {
			continue
		}
		if _, ok := r.unterschriebenerStand(); ok {
			continue
		}
		// Zwischenzeitlich geändert? Dann die frische Fassung nehmen.
		if f, err := s.Get(rt, r.ID); err == nil && f != nil {
			r = f
		}
		if _, ok := r.unterschriebenerStand(); ok || !s.unterschreiben(r) {
			continue
		}
		if s.Put(r) == nil {
			neu = append(neu, r)
		}
	}
	return neu, nil
}

// ── Abgleich nur mit Änderungen ──────────────────────────────────────────────

// Bestandseintrag: Kennung und Stand eines öffentlichen Datensatzes.
type Bestandseintrag struct {
	T RecordType `json:"t"`
	I string     `json:"i"`
	S int64      `json:"s"` // Änderungsdatum in Nanosekunden
}

// Bestandsliste listet den öffentlichen Bestand auf, ohne ihn im Speicher zu
// halten (die Datensätze werden einzeln gelesen).
func (s *Store) Bestandsliste() []Bestandseintrag {
	var out []Bestandseintrag
	for _, rt := range PublicRecordTypes {
		res, err := s.db.Query(s.ctx(), query.Query{Prefix: fmt.Sprintf("/%s/", string(rt))})
		if err != nil {
			continue
		}
		for e := range res.Next() {
			if e.Error != nil {
				break
			}
			var k struct {
				ID        string    `json:"id"`
				UpdatedAt time.Time `json:"updated_at"`
			}
			if json.Unmarshal(e.Value, &k) == nil && k.ID != "" {
				out = append(out, Bestandseintrag{T: rt, I: k.ID, S: k.UpdatedAt.UnixNano()})
			}
		}
		_ = res.Close()
	}
	return out
}

// Fehlende vergleicht die Liste eines anderen Nodes mit dem eigenen Bestand:
// was fehlt hier oder ist dort neuer?
func (s *Store) Fehlende(liste []Bestandseintrag) []Bestandseintrag {
	eigene := map[string]int64{}
	for _, e := range s.Bestandsliste() {
		eigene[string(e.T)+"|"+e.I] = e.S
	}
	var out []Bestandseintrag
	for _, e := range liste {
		if !netzTypen[e.T] || e.I == "" {
			continue
		}
		s, da := eigene[string(e.T)+"|"+e.I]
		// Im Schlüsselverzeichnis werden die Geräte beider Fassungen
		// zusammengeführt – dort zählt jeder Unterschied.
		if !da || e.S > s || (e.T == RecordKeyDir && e.S != s) {
			out = append(out, e)
		}
	}
	return out
}

// OeffentlicherDatensatz liefert einen Datensatz des öffentlichen Bestands,
// auch als Löschmarke; nil für alles andere.
func (s *Store) OeffentlicherDatensatz(t RecordType, id string) *Record {
	for _, p := range PublicRecordTypes {
		if p == t {
			r, err := s.Get(t, id)
			if err != nil {
				return nil
			}
			return r
		}
	}
	return nil
}
