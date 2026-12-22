package p2p

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/fundus/node/internal/storage"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestAbgleichR991(t *testing.T) {
	a, b := r989Node(t), r989Node(t)
	if err := a.host.Connect(context.Background(), peer.AddrInfo{ID: b.host.ID(), Addrs: b.host.Network().ListenAddresses()}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []*Node{a, b} {
		n.store.SetSignatureVerifier(n.VerifySignature)
		n.store.SetSigner(n.ID().String(), n.SignData)
	}
	neu := func(n *Node, id, titel string) *storage.Record {
		r := &storage.Record{ID: id, Type: storage.RecordListing, OwnerID: n.ID().String(), CreatedAt: time.Now(), Data: map[string]any{"title": titel}}
		r.Signature, _ = n.SignData(r.ZumUnterschreiben())
		if err := n.store.Put(r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	titel := func(n *Node, id string) string {
		r, _ := n.store.Get(storage.RecordListing, id)
		if r == nil || r.DeletedAt != nil {
			return ""
		}
		s, _ := r.Data["title"].(string)
		return s
	}
	pid := b.ID().String()
	hole := func(wieviele int) {
		t.Helper()
		_, geholt, err := a.abgleichen(pid)
		if err != nil || geholt != wieviele {
			t.Fatalf("geholt %d statt %d: %v", geholt, wieviele, err)
		}
	}
	for i := 0; i < 600; i++ {
		neu(b, fmt.Sprint("l", i), "erste")
	}
	alt, _ := b.store.Get(storage.RecordListing, "l5")
	hole(600)
	hole(0) // nichts geändert → nichts übertragen
	neu(b, "l5", "zweite")
	hole(1)
	if titel(a, "l5") != "zweite" {
		t.Fatal("Änderung nicht angekommen")
	}

	// Alte Fassung wieder einspielen – mit neuem Datum, auf beiden Wegen.
	alt.UpdatedAt = time.Now().Add(time.Hour)
	roh, _ := json.Marshal(alt)
	_ = a.store.PutSynced(alt)
	_ = a.store.HandleIncoming("fundus.listings", "x", roh)
	// Dieselbe ohne Unterschrift, mit anderem Inhalt.
	falsch := *alt
	falsch.Signature = nil
	falsch.Data = map[string]any{"title": "gefälscht"}
	falsch.UpdatedAt = time.Now().Add(time.Minute)
	roh, _ = json.Marshal(falsch)
	_ = a.store.PutSynced(&falsch)
	_ = a.store.HandleIncoming("fundus.listings", "x", roh)
	jetzt := time.Now()
	falsch.DeletedAt = &jetzt
	_ = a.store.PutSynced(&falsch)
	if titel(a, "l5") != "zweite" {
		t.Fatalf("Fassung verdrängt: %q", titel(a, "l5"))
	}

	// Löschung kommt auch über den Abgleich an.
	_ = b.store.Delete(storage.RecordListing, "l7")
	hole(1)
	if titel(a, "l7") != "" {
		t.Fatal("Löschung nicht übernommen")
	}

	// Bestand von vor R991 (ohne belegtes Datum) wird nachgetragen.
	r := &storage.Record{ID: "uralt", Type: storage.RecordListing, OwnerID: pid, UpdatedAt: time.Now(), Data: map[string]any{"title": "uralt"}}
	r.Signature, _ = b.SignData(r.SigningBytes())
	_ = b.store.Put(r)
	hole(1)
	if l, err := b.store.StandNachtragen(storage.RecordListing); err != nil || len(l) != 1 {
		t.Fatal("nachgetragen: ", len(l), err)
	}
	if l, _ := b.store.StandNachtragen(storage.RecordListing); len(l) != 0 {
		t.Fatal("ein zweites Mal nachgetragen")
	}
	hole(1)
	r.UpdatedAt = time.Now().Add(time.Minute)
	_ = a.store.PutSynced(r)
	if g, _ := a.store.Get(storage.RecordListing, "uralt"); g.Data["_stand"] == nil {
		t.Fatal("Fassung von vor R991 verdrängt die neue")
	}

	// Lokale Typen gibt der Abgleich nicht heraus.
	_ = b.store.Put(&storage.Record{ID: "w", Type: storage.RecordWalletLink, Data: map[string]any{"x": 1}})
	raw, _ := json.Marshal(abgleichFrage{V: 2, Art: "hole", Ids: []storage.Bestandseintrag{{T: storage.RecordWalletLink, I: "w"}}})
	var aw abgleichAntwort
	_ = json.Unmarshal(b.abgleichBeantworten("x", raw), &aw)
	if len(aw.Saetze) != 0 {
		t.Fatal("lokaler Datensatz herausgegeben")
	}

	// Gegenseite von vor R991: antwortet mit allem.
	b.RegisterProtocol(SyncProtocol, func(p string, _ []byte) []byte { return b.abgleichBeantworten(p, []byte("SYNC")) })
	neu(b, "l9", "neunte")
	if _, _, err := a.abgleichen(pid); err != nil || titel(a, "l9") != "neunte" {
		t.Fatal("Abgleich mit älterem Node: ", err, titel(a, "l9"))
	}
}
