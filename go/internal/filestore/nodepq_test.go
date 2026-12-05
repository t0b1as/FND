package filestore

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// R957: Der ML-DSA-Seed des Nodes bleibt über Neustarts derselbe – auch wenn
// node.seed später verschwindet (verschlüsselt wird).
func TestNodePQSeedR957(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, nodeSeedFile), []byte("eins zwei drei vier fuenf sechs sieben acht neun zehn elf zwoelf\n"), 0o600)
	a, ausDatei, err := LoadOrCreateNodePQSeed(dir)
	if err != nil || len(a) != 32 || ausDatei {
		t.Fatal(err, len(a), ausDatei)
	}
	_ = os.Remove(filepath.Join(dir, nodeSeedFile))
	b, ausDatei, err := LoadOrCreateNodePQSeed(dir)
	if err != nil || !bytes.Equal(a, b) || !ausDatei {
		t.Fatal("Seed wechselt, wenn node.seed fehlt")
	}
	// Ohne Wörter: zufällig, dann stabil.
	dir2 := t.TempDir()
	c, _, err := LoadOrCreateNodePQSeed(dir2)
	d, _, _ := LoadOrCreateNodePQSeed(dir2)
	if err != nil || !bytes.Equal(c, d) || bytes.Equal(a, c) {
		t.Fatal("Zufalls-Seed nicht stabil")
	}
	if fi, _ := os.Stat(filepath.Join(dir2, "node.pq")); fi == nil || fi.Mode().Perm() != 0o600 {
		t.Fatal("node.pq fehlt oder ist für andere lesbar")
	}
}
