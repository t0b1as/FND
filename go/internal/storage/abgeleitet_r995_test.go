package storage

import (
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"
)

func r995Store(t testing.TB) *Store {
	s, err := New(t.TempDir(), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestAbgeleitetR995(t *testing.T) {
	s := r995Store(t)
	gebaut := 0
	zahl := func() int {
		v, err := s.Abgeleitet(RecordDriver, "zahl", func(l []*Record) any { gebaut++; return len(l) })
		if err != nil {
			t.Fatal(err)
		}
		return v.(int)
	}
	put := func(id string, typ RecordType) {
		if err := s.Put(&Record{ID: id, Type: typ, Data: map[string]any{"a": 1}}); err != nil {
			t.Fatal(err)
		}
	}
	schritt := func(soll, bau int) {
		t.Helper()
		if n := zahl(); n != soll || gebaut != bau {
			t.Fatalf("Zahl %d (soll %d), gebaut %d (soll %d)", n, soll, gebaut, bau)
		}
	}
	schritt(0, 1)
	schritt(0, 1)
	put("a", RecordDriver)
	schritt(1, 2)
	put("x", RecordRide) // anderer Typ
	schritt(1, 2)
	put("b", RecordDriver)
	_ = s.Delete(RecordDriver, "a")
	schritt(1, 3)
	_ = s.HardDelete(RecordDriver, "b")
	schritt(0, 4)
	put("c", RecordDriver)
	if _, err := s.TypSchrittweiseLeeren(RecordDriver, 10); err != nil {
		t.Fatal(err)
	}
	schritt(0, 5)
}

// Nach einem abgeschlossenen Schreiben darf niemand den alten Stand sehen.
func TestAbgeleitetGleichzeitigR995(t *testing.T) {
	s := r995Store(t)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for k := 0; k < 25; k++ {
				id := fmt.Sprintf("%d-%d", i, k)
				_ = s.Put(&Record{ID: id, Type: RecordDriver, Data: map[string]any{"a": 1}})
				v, _ := s.Abgeleitet(RecordDriver, "ids", func(l []*Record) any {
					m := map[string]bool{}
					for _, r := range l {
						m[r.ID] = true
					}
					return m
				})
				if !v.(map[string]bool)[id] {
					t.Errorf("%s fehlt nach dem Schreiben", id)
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestAusschnitteR995(t *testing.T) {
	s := r995Store(t)
	ids := func(l []*Record) (a []string) {
		for _, r := range l {
			a = append(a, r.ID)
		}
		return
	}
	for _, id := range []string{"z1/000000000900", "z1/000000001800", "z1/000000002700", "z10/000000009000", "z1-a/000000000001", "ohne"} {
		_ = s.Put(&Record{ID: id, Type: RecordViertelstunde, Data: map[string]any{"a": 1}})
	}
	if p := s.Pfade(RecordViertelstunde); !reflect.DeepEqual(p, []string{"z1-a", "z1", "z10"}) {
		t.Fatal(p)
	}
	if l := ids(s.ListAb(RecordViertelstunde, "z1", "000000001800")); !reflect.DeepEqual(l, []string{"z1/000000001800", "z1/000000002700"}) {
		t.Fatal(l)
	}
	if l := ids(s.ListLetzte(RecordViertelstunde, "z1", 2)); !reflect.DeepEqual(l, []string{"z1/000000002700", "z1/000000001800"}) {
		t.Fatal(l)
	}
	// ListPrefix: gleiches Ergebnis wie beim Durchgehen des ganzen Typs.
	for _, id := range []string{"mailbox:0xab:1", "mailbox:0xab:2", "mailbox:0xabc:1", "mailbox:0xaa:9"} {
		_ = s.Put(&Record{ID: id, Type: RecordMailbox, Data: map[string]any{"a": 1}})
	}
	l, err := s.ListPrefix(RecordMailbox, "mailbox:0xab:")
	if err != nil || !reflect.DeepEqual(ids(l), []string{"mailbox:0xab:1", "mailbox:0xab:2"}) {
		t.Fatal(ids(l), err)
	}
	if l, _ := s.ListPrefix(RecordMailbox, ""); len(l) != 4 {
		t.Fatal(len(l))
	}
}

func TestDauerR995(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	s := r995Store(t)
	b := s.neuerStapel()
	for i := 0; i < 20000; i++ {
		id := fmt.Sprintf("mailbox:%03d:%d", i%200, i)
		b.put(datastoreKey(RecordMailbox, id), []byte(`{"id":"`+id+`","type":"mailbox","data":{"a":"x"}}`))
	}
	_ = b.ende()
	t0 := time.Now()
	l, _ := s.ListPrefix(RecordMailbox, "mailbox:007:")
	neu := time.Since(t0)
	t0 = time.Now()
	alle, _ := s.List(RecordMailbox)
	t.Logf("Postfach: %d Sätze in %v, ganzer Typ (%d) in %v", len(l), neu, len(alle), time.Since(t0))
	if len(l) != 100 || len(alle) != 20000 {
		t.Fatal(len(l), len(alle))
	}
}
