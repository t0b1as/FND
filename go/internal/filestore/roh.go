package filestore

// Chunks ohne JSON übertragen (R992, siehe p2p/roh.go).

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

const ChunkProtocolRoh = "/fundus/chunk/2.0.0"

// rohAdapter: zusätzliche Fähigkeit des P2P-Nodes (in Tests nicht vorhanden).
type rohAdapter interface {
	RegisterRoh(protocol string, h func(peerID string, kopf, rumpf []byte) ([]byte, []byte))
	FrageRoh(ctx context.Context, peerID, protocol string, kopf, rumpf []byte) ([]byte, []byte, error)
}

func (fs *FileStore) rohAnmelden() {
	r, ok := fs.p2p.(rohAdapter)
	if !ok {
		return
	}
	r.RegisterRoh(ChunkProtocolRoh, func(peerID string, kopf, rumpf []byte) ([]byte, []byte) {
		var req ChunkRequest
		if json.Unmarshal(kopf, &req) != nil {
			k, _ := json.Marshal(ChunkResponse{Error: "ungültige Anfrage"})
			return k, nil
		}
		if req.Op == "store" {
			req.Data = rumpf
		}
		resp := fs.chunkBeantworten(peerID, req)
		daten := resp.Data
		resp.Data = nil
		k, _ := json.Marshal(resp)
		return k, daten
	})
}

// chunkFrage stellt eine Anfrage an einen Peer: ohne JSON, wenn er das kann,
// sonst auf dem früheren Weg.
func (fs *FileStore) chunkFrage(ctx context.Context, peerID string, req ChunkRequest) (ChunkResponse, error) {
	var resp ChunkResponse
	if r, ok := fs.p2p.(rohAdapter); ok && !fs.kenntRohNicht(peerID) {
		daten := req.Data
		kurz := req
		kurz.Data = nil
		kopf, err := json.Marshal(kurz)
		if err != nil {
			return resp, err
		}
		ak, ar, err := r.FrageRoh(ctx, peerID, ChunkProtocolRoh, kopf, daten)
		if err == nil {
			if err := json.Unmarshal(ak, &resp); err != nil {
				return resp, err
			}
			resp.Data = ar
			return resp, nil
		}
		if !strings.Contains(err.Error(), "protocols not supported") {
			return resp, err
		}
		fs.ohneRoh.Store(peerID, time.Now())
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return resp, err
	}
	antwort, err := fs.sendAndReceive(ctx, peerID, raw)
	if err != nil {
		return resp, err
	}
	err = json.Unmarshal(antwort, &resp)
	return resp, err
}

// kenntRohNicht: Der Peer hat vor Kurzem abgelehnt. Nach zehn Minuten wird neu
// gefragt – er könnte inzwischen aktualisiert sein.
func (fs *FileStore) kenntRohNicht(peerID string) bool {
	v, ok := fs.ohneRoh.Load(peerID)
	if !ok {
		return false
	}
	if t, _ := v.(time.Time); time.Since(t) < 10*time.Minute {
		return true
	}
	fs.ohneRoh.Delete(peerID)
	return false
}
