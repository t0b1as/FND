package filestore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fundus/node/internal/identity"
)

// R985: Die Adresse der Node-Wallet kommt aus dem Schlüssel – sie muss der
// bisherigen (zweiten) Ableitung aufs Zeichen gleichen.
func TestNodeWalletAdresseR985(t *testing.T) {
	dir := t.TempDir()
	neu, err := loadOrCreateNodeWallet(dir)
	if err != nil || !neu.Created {
		t.Fatalf("anlegen: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, nodeSeedFile))
	alt, _ := identity.DeriveNodeAddressFromSeed(strings.Fields(string(raw)))
	wieder, err := loadOrCreateNodeWallet(dir)
	if err != nil {
		t.Fatal(err)
	}
	if wieder.Address != alt || wieder.Address != neu.Address {
		t.Fatalf("Adresse weicht ab: neu %s, geladen %s, alt %s", neu.Address, wieder.Address, alt)
	}
}
