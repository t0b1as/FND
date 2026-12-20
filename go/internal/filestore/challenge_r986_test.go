package filestore

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/fundus/node/internal/chain"
	"go.uber.org/zap"
)

type r986Netz struct {
	ziel     *FileStore
	alt      bool // Provider mit Stand vor R986: kennt "proof" nicht
	bytes    int
	ops      map[string]int
	ausgefallen bool
}

func (n *r986Netz) ID() interface{ String() string }      { return nil }
func (n *r986Netz) Peers() []interface{ String() string } { return nil }
func (n *r986Netz) DHTput(context.Context, string, []byte) error { return nil }
func (n *r986Netz) DHTget(context.Context, string) ([]byte, error) { return nil, errors.New("nichts") }
func (n *r986Netz) SendToPeer(context.Context, string, string, []byte) error { return nil }
func (n *r986Netz) RegisterProtocol(string, func(string, []byte) []byte) {}
func (n *r986Netz) SetTopicHandler(string, func([]byte))                 {}
func (n *r986Netz) Publish(context.Context, string, []byte) error        { return nil }
func (n *r986Netz) SendAndReceive(_ context.Context, _ string, _ string, data []byte) ([]byte, error) {
	if n.ausgefallen {
		return nil, errors.New("nicht erreichbar")
	}
	var req ChunkRequest
	_ = json.Unmarshal(data, &req)
	n.ops[req.Op]++
	if n.alt && req.Op == "proof" {
		return json.Marshal(ChunkResponse{OK: false, Error: "unbekannte Operation"})
	}
	out := n.ziel.handleChunkRequest("verbraucher", data)
	n.bytes += len(out)
	return out, nil
}

func r986Store(t *testing.T, netz P2PAdapter) *FileStore {
	t.Helper()
	dir := t.TempDir()
	key, _ := crypto.GenerateKey()
	fs := &FileStore{
		cfg:           Config{DataDir: dir, AllocGB: 1, OfferGB: 1},
		p2p:           netz,
		log:           zap.NewNop(),
		chunks:        make(map[string]string),
		volumes:       newVolumeManager(dir, zap.NewNop()),
		chunkRefs:     newChunkRefIndex(dir),
		hostingLedger: newHostingLedger(dir),
		receipts:      newReceiptStore(dir, zap.NewNop()),
		signerKey:     key,
	}
	fs.selfAddr = chain.PubkeyToAddress(&key.PublicKey)
	fs.rewardAddr = fs.selfAddr
	return fs
}

func TestVorhaltungsNachweisR986(t *testing.T) {
	anbieter := r986Store(t, nil)
	netz := &r986Netz{ziel: anbieter, ops: map[string]int{}}
	kunde := r986Store(t, netz)

	daten := make([]byte, 600*1024)
	for i := range daten {
		daten[i] = byte(i * 7)
	}
	h := blake3Sum256(daten)
	hash := hex.EncodeToString(h[:])
	if err := anbieter.storeChunkWithOwner(hash, daten, "fremd"); err != nil {
		t.Fatal(err)
	}
	if err := kunde.storeChunkWithOwner(hash, daten, "file:x"); err != nil {
		t.Fatal(err)
	}
	prov := anbieter.selfAddr.Hex()
	kunde.hostingLedger.record(hash, prov, "peerA", len(daten))
	alt := time.Now().Add(-2 * time.Hour).Unix()
	kunde.hostingLedger.markRewarded(hash, prov, alt)
	ctx := context.Background()

	// 1) Ausschnitt-Nachweis: bestanden, Quittung ausgestellt, kaum Daten.
	kunde.hostingDurchgang(ctx, time.Hour)
	if netz.ops["proof"] != 1 || netz.ops["fetch"] != 0 || netz.ops["receipt"] != 1 {
		t.Fatalf("Aufrufe: %v", netz.ops)
	}
	if netz.bytes > 2000 {
		t.Fatalf("zu viel übertragen: %d Bytes", netz.bytes)
	}
	if anbieter.receipts.Count() != 1 {
		t.Fatalf("Quittung nicht angekommen: %d", anbieter.receipts.Count())
	}
	if len(kunde.hostingLedger.due(time.Hour)) != 0 {
		t.Fatal("Eintrag nicht als vergütet markiert")
	}

	// 2) Provider hat den Chunk verfälscht: nicht bestanden, danach Pause.
	pfad := filepath.Join(anbieter.cfg.DataDir, "chunks", hash[:2], hash)
	if err := os.WriteFile(pfad, make([]byte, len(daten)), 0o640); err != nil {
		t.Fatal(err)
	}
	kunde.hostingLedger.markRewarded(hash, prov, alt)
	netz.ops = map[string]int{}
	kunde.hostingDurchgang(ctx, time.Hour)
	if netz.ops["proof"] != 1 || netz.ops["receipt"] != 0 || anbieter.receipts.Count() != 1 {
		t.Fatalf("verfälschter Chunk wurde quittiert: %v", netz.ops)
	}
	kunde.hostingDurchgang(ctx, time.Hour)
	if netz.ops["proof"] != 1 {
		t.Fatalf("keine Pause nach Fehlschlag: %v", netz.ops)
	}

	// 3) Provider mit altem Stand: Rückfall auf den ganzen Chunk.
	_ = os.WriteFile(pfad, daten, 0o640)
	kunde.challengeWarten = nil
	netz.alt = true
	netz.ops = map[string]int{}
	kunde.hostingDurchgang(ctx, time.Hour)
	if netz.ops["proof"] != 1 || netz.ops["fetch"] != 1 || netz.ops["receipt"] != 1 {
		t.Fatalf("Rückfall: %v", netz.ops)
	}

	// 4) Unsinnige Aufträge lehnt der Provider ab.
	for _, req := range []ChunkRequest{
		{Op: "proof", ChunkHash: hash, Data: []byte("12345678"), Offset: 0, Length: proofFensterMax + 1},
		{Op: "proof", ChunkHash: hash, Data: []byte("1"), Offset: 0, Length: 10},
		{Op: "proof", ChunkHash: hash, Data: []byte("12345678"), Offset: int64(len(daten)), Length: 10},
		{Op: "proof", ChunkHash: "x", Data: []byte("12345678"), Offset: 0, Length: 10},
	} {
		raw, _ := json.Marshal(req)
		var resp ChunkResponse
		_ = json.Unmarshal(anbieter.handleChunkRequest("p", raw), &resp)
		if resp.OK {
			t.Fatalf("angenommen: %+v", req)
		}
	}

	// 5) Rückfall ist je Durchgang begrenzt.
	lauf := &challengeLauf{voll: challengeVollJeLauf}
	e := kunde.hostingLedger.due(0)[0]
	netz.ops = map[string]int{}
	if erg := kunde.challengeAndRewardHosting(ctx, e, lauf); erg != challengeUebersprungen || netz.ops["fetch"] != 0 {
		t.Fatalf("Obergrenze greift nicht: %v %v", erg, netz.ops)
	}
}
