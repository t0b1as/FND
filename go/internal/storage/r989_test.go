package storage

import (
	"encoding/json"
	"testing"
	"time"

	"go.uber.org/zap"
)

// Rein lokale Typen dürfen von anderen Nodes weder geschrieben noch gelöscht werden.
func TestNetzTypenR989(t *testing.T) {
	s, err := New(t.TempDir(), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	lokal := []RecordType{RecordWalletLink, RecordAddressBook, RecordPartnerProfile, RecordPartnerSalt, RecordOutbox,
		RecordMarktZahlung, RecordMarktUeberweisung, RecordTxIndex, RecordTxIndexStand, RecordZaehlerStand,
		RecordAblesung, RecordViertelstunde, RecordViertelTag, RecordFeedMedia}
	spaeter := time.Now().Add(time.Hour)
	for _, rt := range lokal {
		if err := s.Put(&Record{ID: "x", Type: rt, Data: map[string]any{"v": "mein"}}); err != nil {
			t.Fatal(rt, err)
		}
		for _, weg := range []*time.Time{nil, &spaeter} {
			r := &Record{ID: "x", Type: rt, UpdatedAt: spaeter, DeletedAt: weg, Data: map[string]any{"v": "fremd"}}
			raw, _ := json.Marshal(r)
			_ = s.PutSynced(r)
			for _, topic := range []string{"fundus.mailbox", "fundus.listings", "fundus.histsync"} {
				_ = s.HandleIncoming(topic, "peer", raw)
			}
		}
		got, err := s.Get(rt, "x")
		if err != nil || got == nil || got.DeletedAt != nil || got.Data["v"] != "mein" {
			t.Errorf("%s von außen verändert: %+v %v", rt, got, err)
		}
	}
	for _, rt := range []RecordType{RecordListing, RecordMailbox, RecordKeyDir, RecordContacts, RecordPurchase} {
		if err := s.PutSynced(&Record{ID: "n", Type: rt, UpdatedAt: time.Now(), Data: map[string]any{"v": 1}}); err != nil {
			t.Errorf("%s abgelehnt: %v", rt, err)
		}
		if got, _ := s.Get(rt, "n"); got == nil {
			t.Errorf("%s nicht gespeichert", rt)
		}
	}
}
