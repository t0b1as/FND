package filestore

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Fremde Nodes dürfen weder löschen noch falsche Inhalte ablegen noch aus dem
// Chunk-Verzeichnis ausbrechen noch den Node zum Absturz bringen.
func TestChunkAnfragenR989(t *testing.T) {
	fs := r986Store(t, nil)
	frage := func(r ChunkRequest) (a ChunkResponse) {
		raw, _ := json.Marshal(r)
		_ = json.Unmarshal(fs.handleChunkRequest("fremd", raw), &a)
		return
	}
	kennung := func(b string) string { h := blake3Sum256([]byte(b)); return hex.EncodeToString(h[:]) }

	for _, k := range []string{"", "a", "..", "../../opfer.txt", "manifest_../../x", kennung("x")[:63], kennung("x") + "/", "manifest_"} {
		for _, op := range []string{"store", "fetch", "proof", "delete"} {
			if frage(ChunkRequest{Op: op, ChunkHash: k, Data: []byte("fremd123"), Length: 4}).OK {
				t.Errorf("%s %q angenommen", op, k)
			}
		}
	}
	// Nichts außerhalb des Chunk-Verzeichnisses.
	for _, p := range []string{"../opfer.txt", "../../opfer.txt"} {
		if _, err := os.Stat(filepath.Join(fs.cfg.DataDir, p)); err == nil {
			t.Fatal("Ausbruch aus dem Verzeichnis: ", p)
		}
	}
	mein := kennung("mein")
	if err := fs.storeChunkWithOwner(mein, []byte("mein"), "file:x"); err != nil {
		t.Fatal(err)
	}
	if frage(ChunkRequest{Op: "delete", ChunkHash: mein}).OK {
		t.Fatal("fremdes Löschen angenommen")
	}
	if b, err := fs.loadChunkLocal(mein); err != nil || string(b) != "mein" {
		t.Fatal("eigener Chunk weg: ", err)
	}
	if frage(ChunkRequest{Op: "store", ChunkHash: kennung("echt"), Data: []byte("falsch")}).OK {
		t.Fatal("falscher Inhalt angenommen")
	}
	if !frage(ChunkRequest{Op: "store", ChunkHash: kennung("echt"), Data: []byte("echt")}).OK {
		t.Fatal("richtiger Inhalt abgelehnt")
	}
	// Manifeste: nur für die Datei, deren Kennung sie tragen.
	d := kennung("datei")
	m, _ := json.Marshal(FileManifest{ContentHash: d})
	if frage(ChunkRequest{Op: "store", ChunkHash: "manifest_" + mein, Data: m}).OK {
		t.Fatal("fremdes Manifest untergeschoben")
	}
	if !frage(ChunkRequest{Op: "store", ChunkHash: "manifest_" + d, Data: m}).OK {
		t.Fatal("echtes Manifest abgelehnt")
	}
}

// Beschädigte Dateien (harter Neustart) werden erkannt und ersetzt.
func TestBeschaedigterChunkR989(t *testing.T) {
	fs := r986Store(t, nil)
	h := blake3Sum256([]byte("inhalt"))
	k := hex.EncodeToString(h[:])
	pfad := filepath.Join(fs.cfg.DataDir, "chunks", k[:2], k)
	neu := func() {
		if err := fs.storeChunkWithOwner(k, []byte("inhalt"), "file:x"); err != nil {
			t.Fatal(err)
		}
		if b, err := fs.loadChunkLocal(k); err != nil || string(b) != "inhalt" {
			t.Fatalf("nicht repariert: %q %v", b, err)
		}
	}
	neu()
	_ = os.WriteFile(pfad, nil, 0o640) // leer, wie beim Start vorgefunden
	fs.used = 0
	neu()
	_ = os.Remove(pfad) // weg
	neu()
	_ = os.WriteFile(pfad, []byte("INHALT"), 0o640) // gleiche Länge, falscher Inhalt
	fs.chunkGeprueft.Delete(k)                      // wie nach einem Neustart
	if _, err := fs.loadChunkLocal(k); err == nil {
		t.Fatal("beschädigter Inhalt ausgeliefert")
	}
	neu()
	if fs.used != 6 {
		t.Fatalf("Belegung falsch gezählt: %d", fs.used)
	}
	// Eine halbe Indexdatei wird beiseitegelegt, nicht überschrieben.
	p := filepath.Join(fs.cfg.DataDir, "fileindex.json")
	_ = os.WriteFile(p, []byte(`[{"hash":"ab`), 0o640)
	NewLocalIndex(fs.cfg.DataDir).Add(k, "n", 1, "")
	if b, _ := os.ReadFile(p + ".unlesbar"); string(b) != `[{"hash":"ab` {
		t.Fatal("unlesbare Liste nicht aufgehoben")
	}
	if NewLocalIndex(fs.cfg.DataDir).Count() != 1 {
		t.Fatal("neue Liste nicht gespeichert")
	}
}
