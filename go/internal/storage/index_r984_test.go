package storage

import (
	"context"
	"testing"

	"go.uber.org/zap"
)

// R984: Der Index wird beim Start nicht mehr neu geschrieben, bleibt aber
// benutzbar und wird bei geändertem Aufbau einmal erneuert.
func TestIndexStandR984(t *testing.T) {
	dir := t.TempDir()
	s, err := New(dir, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	if s.indexStand("inv", RecordListing) == "" || s.indexStand("idx", RecordListing) == "" {
		t.Fatal("Stand nach dem ersten Start nicht gesetzt")
	}
	rec := &Record{ID: "a1", Type: RecordListing, OwnerID: "o", Data: map[string]interface{}{"title": "Zahnriemenscheibe", "content_hash": "0xABC"}}
	if err := s.Put(rec); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(&Record{ID: "a2", Type: RecordListing, OwnerID: "o", Data: map[string]interface{}{"title": "Lagerbock"}}); err != nil {
		t.Fatal(err)
	}
	term := "zah"
	ids, _ := s.idsForTerm(RecordListing, term)
	if _, ok := ids["a1"]; !ok {
		t.Fatalf("Term nach Put nicht im Index: %v", ids)
	}
	// Fremden Eintrag einschmuggeln: bleibt er nach dem Neustart liegen, wurde
	// NICHT neu aufgebaut.
	marke := invTermKey(RecordListing, "zzz", "geist")
	_ = s.db.Put(context.Background(), marke, []byte{1})
	s.Close()

	s, err = New(dir, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.db.Has(context.Background(), marke); !ok {
		t.Fatal("Index wurde trotz gültigem Stand neu aufgebaut")
	}
	ids, _ = s.idsForTerm(RecordListing, term)
	if _, ok := ids["a1"]; !ok {
		t.Fatal("Index nach Neustart nicht mehr benutzbar")
	}
	if id, _ := s.FindByField(RecordListing, "content_hash", "abc"); id != "a1" {
		t.Fatalf("Feldindex nach Neustart: %q", id)
	}
	// Endgültiges Löschen räumt den Index mit auf.
	if err := s.HardDelete(RecordListing, "a1"); err != nil {
		t.Fatal(err)
	}
	ids, _ = s.idsForTerm(RecordListing, term)
	if _, ok := ids["a1"]; ok {
		t.Fatal("HardDelete ließ Indexeinträge liegen")
	}
	if id, _ := s.FindByField(RecordListing, "content_hash", "abc"); id != "" {
		t.Fatalf("HardDelete ließ Feldindex liegen: %q", id)
	}
	// Geänderter Aufbau → einmaliger Neuaufbau, der Geist verschwindet,
	// vorhandene Datensätze bleiben auffindbar.
	s.indexStandSetzen("inv", RecordListing, "alt")
	s.Close()
	s, err = New(dir, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if ok, _ := s.db.Has(context.Background(), marke); ok {
		t.Fatal("Neuaufbau bei geändertem Stand blieb aus")
	}
	ids, _ = s.idsForTerm(RecordListing, "lag")
	if _, ok := ids["a2"]; !ok {
		t.Fatal("Neuaufbau hat Bestand nicht erfasst")
	}
	if s.indexStand("inv", RecordListing) != indexStandSoll(invTextFields[RecordListing]) {
		t.Fatal("Stand nach Neuaufbau nicht gesetzt")
	}
}
