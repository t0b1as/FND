package storage

// Aufbereitete Bestände, die nur bei Änderungen neu entstehen (R995).
//
// Viele Seiten lasen bei jedem Aufruf einen ganzen Datentyp, wandelten jeden
// Eintrag um und prüften seine Unterschrift – mit demselben Ergebnis wie beim
// Aufruf davor. Hier bleibt das Ergebnis liegen, bis sich an dem Typ etwas
// ändert.

import (
	"encoding/json"
	"strings"
	"sync"
	"time"

	leveldb "github.com/ipfs/go-ds-leveldb"
	"github.com/syndtr/goleveldb/leveldb/iterator"
	"github.com/syndtr/goleveldb/leveldb/util"
)

const (
	abgeleitetMaxSaetze = 5000             // größere Bestände werden nicht vorgehalten
	abgeleitetFrist     = 10 * time.Minute // unbenutzt so lange, dann wird der Speicher frei
)

type abgeleitetEintrag struct {
	bau     sync.Mutex // nur einer baut, die anderen warten
	gueltig bool
	version uint64
	wert    any
	benutzt time.Time
}

type abgeleitetSpeicher struct {
	mu       sync.Mutex
	version  map[RecordType]uint64
	eintrag  map[string]*abgeleitetEintrag
	geraeumt time.Time
}

// typGeaendert: nach jedem Schreiben und Löschen. Wer gleichzeitig baut, legt
// sein Ergebnis unter der alten Fassung ab; es gilt damit schon als überholt.
func (s *Store) typGeaendert(t RecordType) {
	a := &s.abgeleitet
	a.mu.Lock()
	if a.version == nil {
		a.version = map[RecordType]uint64{}
	}
	a.version[t]++
	a.mu.Unlock()
}

// Abgeleitet liefert bau(alle Sätze des Typs) und merkt sich das Ergebnis, bis
// sich der Typ ändert. Der Wert gehört ALLEN Aufrufern: nur lesen, vor dem
// Sortieren kopieren. bau darf nur von den Sätzen abhängen, nicht von der Zeit,
// der Anmeldung oder anderen Datentypen.
func (s *Store) Abgeleitet(t RecordType, name string, bau func([]*Record) any) (any, error) {
	a := &s.abgeleitet
	schluessel := string(t) + "|" + name
	a.mu.Lock()
	if a.eintrag == nil {
		a.eintrag = map[string]*abgeleitetEintrag{}
	}
	e := a.eintrag[schluessel]
	if e == nil {
		e = &abgeleitetEintrag{}
		a.eintrag[schluessel] = e
	}
	jetzt := time.Now()
	if jetzt.Sub(a.geraeumt) > time.Minute {
		a.geraeumt = jetzt
		for k, x := range a.eintrag {
			if x != e && jetzt.Sub(x.benutzt) > abgeleitetFrist {
				delete(a.eintrag, k) // wer gerade darin baut, behält seinen Zeiger
			}
		}
	}
	e.benutzt = jetzt
	a.mu.Unlock()

	e.bau.Lock()
	defer e.bau.Unlock()
	a.mu.Lock()
	version := a.version[t] // VOR dem Lesen, siehe typGeaendert
	a.mu.Unlock()
	if e.gueltig && e.version == version {
		return e.wert, nil
	}
	saetze, err := s.List(t)
	if err != nil {
		return nil, err
	}
	wert := bau(saetze)
	e.gueltig, e.version, e.wert = len(saetze) <= abgeleitetMaxSaetze, version, wert
	if !e.gueltig {
		e.wert = nil
	}
	return wert, nil
}

// ── Ausschnitte großer, sortierter Bestände (R995) ──────────────────────────
//
// Für Typen mit Kennungen der Form "<pfad>/<zeit, feste Breite>". Gelesen wird
// nur der verlangte Teil, nicht der ganze Bestand.

func (s *Store) bereich(t RecordType, von, bis string) (iterator.Iterator, bool) {
	l, ok := s.db.(*leveldb.Datastore)
	if !ok {
		return nil, false
	}
	p := "/" + string(t) + "/"
	return l.DB.NewIterator(&util.Range{Start: []byte(p + von), Limit: []byte(p + bis)}, nil), true
}

// Pfade: die ersten Kennungsteile, die es in diesem Typ gibt.
func (s *Store) Pfade(t RecordType) (aus []string) {
	it, ok := s.bereich(t, "", "\xff")
	if !ok {
		return nil
	}
	defer it.Release()
	p := "/" + string(t) + "/"
	for da := it.First(); da; {
		pfad, _, ok := strings.Cut(strings.TrimPrefix(string(it.Key()), p), "/")
		if !ok { // Kennung ohne Pfad
			da = it.Next()
			continue
		}
		aus = append(aus, pfad)
		da = it.Seek([]byte(p + pfad + "0")) // '0' folgt direkt auf '/'
	}
	return aus
}

// ListAb: alle Sätze unter pfad mit Kennung ab "<pfad>/<ab>", älteste zuerst.
func (s *Store) ListAb(t RecordType, pfad, ab string) (aus []*Record) {
	it, ok := s.bereich(t, pfad+"/"+ab, pfad+"0")
	if !ok {
		return nil
	}
	defer it.Release()
	for it.Next() {
		var r Record
		if json.Unmarshal(it.Value(), &r) == nil && r.DeletedAt == nil {
			aus = append(aus, &r)
		}
	}
	return aus
}

// ListLetzte: die n Sätze mit der höchsten Kennung unter pfad, neueste zuerst.
func (s *Store) ListLetzte(t RecordType, pfad string, n int) (aus []*Record) {
	it, ok := s.bereich(t, pfad+"/", pfad+"0")
	if !ok {
		return nil
	}
	defer it.Release()
	for da := it.Last(); da && len(aus) < n; da = it.Prev() {
		var r Record
		if json.Unmarshal(it.Value(), &r) == nil && r.DeletedAt == nil {
			aus = append(aus, &r)
		}
	}
	return aus
}
