package api

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/fundus/node/internal/identity"
	"github.com/fundus/node/internal/storage"
	"go.uber.org/zap"
)

func TestPruefMerkerR995(t *testing.T) {
	m := &pruefMerker{}
	n := 0
	f := func(v bool, teile ...string) bool { return m.frage(func() bool { n++; return v }, teile...) }
	if !f(true, "a", "bc") || !f(false, "a", "bc") || n != 1 {
		t.Fatal("nicht gemerkt", n)
	}
	if f(false, "ab", "c") || n != 2 {
		t.Fatal("Teile verschiebbar")
	}
	for i := 0; i < pruefMerkerMax+10; i++ {
		f(true, fmt.Sprint(i))
	}
	if len(m.neu)+len(m.alt) > 2*pruefMerkerMax {
		t.Fatal("wächst unbegrenzt")
	}
}

func TestFahrerUndFeedR995(t *testing.T) {
	st, err := storage.New(t.TempDir(), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := &Server{store: st, log: zap.NewNop()}
	kunde, fahrer := r1000Konto(t, "k1"), r1000Konto(t, "f1")
	stern := func(ride string, n int) {
		_ = st.Put(r1000Satz(t, "ride:"+ride, kunde, fahrer, kunde, n, time.Now().Unix()))
	}
	stern("1", 5)
	stern("2", 4)
	if r := s.driverRating(fahrer.FundusID); r["count"] != 2 || r["avg"] != 4.5 {
		t.Fatal(r)
	}
	stern("4", 3)
	if r := s.driverRating(strings.ToUpper(fahrer.FundusID)); r["count"] != 3 || r["avg"] != 4.0 {
		t.Fatal("alter Stand", r)
	}
	if r := s.driverRating("0xee"); r["count"] != 0 {
		t.Fatal(r)
	}
}

// Der gemerkte Feed: gleiche Antwort wie frisch gelesen, Fälschungen fallen auf.
func TestFeedGemerktR995(t *testing.T) {
	st, err := storage.New(t.TempDir(), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := &Server{store: st, log: zap.NewNop()}
	id, err := identity.Derive("feed@test.de", "ein-langes-passwort-995")
	if err != nil {
		t.Fatal(err)
	}
	fid, pub := strings.ToLower(id.FundusID), id.PublicRecord().Ed25519PubKey
	like := func(n int, post, wert string) *storage.Record {
		sig, _ := id.Sign(feedReaktionSignaturtext("like", post, "", fid, int64(n), wert))
		return &storage.Record{ID: fmt.Sprintf("react:%s:%d", post, n), Type: storage.RecordPostReact,
			Data: map[string]any{"kind": "like", "post": post, "target": "", "fid": fid, "pub": pub, "sig": sig, "ts": n, "payload": wert}}
	}
	for i := 0; i < 300; i++ {
		if err := st.Put(like(i, fmt.Sprintf("p%d", i%3), "1")); err != nil {
			t.Fatal(err)
		}
	}
	t0 := time.Now()
	idx := s.feedReaktionenIndex()
	erst := time.Since(t0)
	if len(idx) != 3 || len(idx["p0"]) != 100 {
		t.Fatal(len(idx), len(idx["p0"]))
	}
	t0 = time.Now()
	s.feedReaktionenIndex()
	t.Logf("300 Reaktionen: zuerst %v, danach %v", erst, time.Since(t0))
	falsch := like(500, "p0", "1")
	falsch.Data["payload"] = "0" // nachträglich verändert
	_ = st.Put(falsch)
	if n := len(s.feedReaktionenIndex()["p0"]); n != 100 {
		t.Fatal("gefälschte Reaktion zählt: ", n)
	}
	_ = st.Put(like(501, "p0", "1"))
	if n := len(s.feedReaktionenIndex()["p0"]); n != 101 {
		t.Fatal("neue Reaktion fehlt: ", n)
	}
	for i := 1; i <= 3; i++ {
		_ = st.Put(&storage.Record{ID: fmt.Sprintf("p%d", i), Type: storage.RecordPost, Data: map[string]any{"ts": i}})
	}
	if l, _ := s.feedBeitraege(); len(l) != 3 || l[0].ID != "p3" {
		t.Fatal("Reihenfolge")
	}
}
