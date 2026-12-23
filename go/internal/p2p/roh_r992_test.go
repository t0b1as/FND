package p2p

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
)

func r992Paar(t *testing.T) (*Node, *Node) {
	a, b := r989Node(t), r989Node(t)
	if err := a.host.Connect(context.Background(), peer.AddrInfo{ID: b.host.ID(), Addrs: b.host.Network().ListenAddresses()}); err != nil {
		t.Fatal(err)
	}
	return a, b
}

func TestRohGrenzenR992(t *testing.T) {
	a, b := r992Paar(t)
	b.RegisterRoh("/t/1", func(_ string, k, r []byte) ([]byte, []byte) {
		if string(k) == "knall" {
			panic("knall")
		}
		return k, r
	})
	ctx, abbr := context.WithTimeout(context.Background(), 10*time.Second)
	defer abbr()
	id := b.ID().String()
	if k, r, err := a.FrageRoh(ctx, id, "/t/1", []byte("{}"), nil); err != nil || string(k) != "{}" || len(r) != 0 {
		t.Fatal(k, r, err)
	}
	if _, _, err := a.FrageRoh(ctx, id, "/t/1", []byte("knall"), nil); err == nil {
		t.Fatal("Programmfehler blieb unbemerkt")
	}
	if _, _, err := a.FrageRoh(ctx, id, "/t/1", nil, make([]byte, rohRumpfMax+1)); err == nil {
		t.Fatal("zu große Nachricht angenommen")
	}
	if _, _, err := a.FrageRoh(ctx, id, "/t/2", nil, nil); err == nil || !strings.Contains(err.Error(), "protocols not supported") {
		t.Fatal("Absage nicht erkennbar: ", err)
	}
	if _, _, err := rohLesen(bytes.NewReader([]byte{0, 0, 0, 0, 0xff, 0xff, 0xff, 0xff})); err == nil {
		t.Fatal("erfundene Länge angenommen")
	}
	s := neueRohSperre()
	for i := 0; i < rohJePeer; i++ {
		if !s.nehmen("x", 0) {
			t.Fatal("Platz verweigert")
		}
	}
	if s.nehmen("x", 10*time.Millisecond) || !s.nehmen("y", 0) {
		t.Fatal("Grenze je Peer greift nicht")
	}
	go func() { time.Sleep(20 * time.Millisecond); s.geben("x") }()
	if !s.nehmen("x", 2*time.Second) {
		t.Fatal("freier Platz nicht erkannt")
	}
}
