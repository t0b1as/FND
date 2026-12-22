package filestore

import (
	"github.com/fundus/node/internal/dauerhaft"
	"crypto/ecdsa"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/fundus/node/internal/chain"

	"github.com/fundus/node/internal/identity"
)

// Dateinamen der persistenten Node-Wallet im DataDir.
//   - node.seed: 30 Seed-Wörter (neu, WIEDERHERSTELLBAR). Bevorzugt.
//   - node.key:  roher Hex-Schlüssel (Altbestand, NICHT wiederherstellbar).
// Beide enthalten ein GEHEIMNIS und werden mit 0600 (nur Besitzer) angelegt.
const (
	nodeSeedFile = "node.seed"
	nodeKeyFile  = "node.key"
)

// NodeWalletInfo beschreibt die Node-Wallet nach dem Laden/Erzeugen.
type NodeWalletInfo struct {
	Key       *ecdsa.PrivateKey
	Address   string   // abgeleitete Fundus-Adresse (0x…)
	SeedWords []string // nur gesetzt, wenn NEU erzeugt (zum einmaligen Anzeigen)
	Created   bool     // true = beim ersten Start neu erzeugt
	FromSeed  bool     // true = seed-basiert (wiederherstellbar)
}

// loadOrCreateNodeWallet lädt die persistente Node-Wallet oder erzeugt beim
// ersten Start eine neue. Neue Wallets sind SEED-BASIERT: 30 zufällige Wörter,
// aus denen der Schlüssel abgeleitet wird. Die Seed wird gespeichert und einmal
// zurückgegeben, damit der Betreiber sie sichern kann — so ist die Wallet (und
// der Verdienst) wiederherstellbar, falls die Node-Daten verloren gehen.
//
// Priorität beim Laden:
//  1. node.seed (seed-basiert, wiederherstellbar) — bevorzugt.
//  2. node.key (roher Hex, Altbestand) — weiter unterstützt, aber NICHT
//     wiederherstellbar. Wird NICHT automatisch migriert (der Schlüssel bleibt
//     gültig; ein Wechsel würde die Adresse und damit den Verdienst ändern).
//  3. Nichts vorhanden → neue seed-basierte Wallet erzeugen.
func loadOrCreateNodeWallet(keyDir string) (*NodeWalletInfo, error) {
	if keyDir == "" {
		return nil, fmt.Errorf("filestore: kein Verzeichnis für Node-Wallet")
	}
	seedPath := filepath.Join(keyDir, nodeSeedFile)
	keyPath := filepath.Join(keyDir, nodeKeyFile)

	// 1. Seed-basierte Wallet laden (bevorzugt).
	if raw, err := os.ReadFile(seedPath); err == nil {
		words := strings.Fields(string(raw))
		key, err := identity.DeriveNodePrivateKeyFromSeed(words)
		if err != nil {
			return nil, fmt.Errorf("filestore: node.seed unlesbar: %w", err)
		}
		// R985: Adresse aus dem eben abgeleiteten Schlüssel bilden statt die
		// Schlüsselableitung (128 MiB, mehrere Sekunden auf einem Pi) ein
		// zweites Mal laufen zu lassen. Ergebnis identisch (Test).
		addr := chain.PubkeyToAddress(&key.PublicKey).Hex()
		return &NodeWalletInfo{Key: key, Address: addr, Created: false, FromSeed: true}, nil
	}

	// 2. Alten rohen Hex-Schlüssel laden (Rückwärtskompatibilität).
	if raw, err := os.ReadFile(keyPath); err == nil {
		keyHex := strings.TrimPrefix(strings.TrimSpace(string(raw)), "0x")
		key, err := crypto.HexToECDSA(keyHex)
		if err != nil {
			return nil, fmt.Errorf("filestore: node.key unlesbar: %w", err)
		}
		addr := crypto.PubkeyToAddress(key.PublicKey).Hex()
		return &NodeWalletInfo{Key: key, Address: addr, Created: false, FromSeed: false}, nil
	}

	// 3. Nichts vorhanden → neue seed-basierte Wallet erzeugen.
	words, _, err := identity.GenerateWallet() // Adresse unten mit der Node-Ableitung
	if err != nil {
		return nil, fmt.Errorf("filestore: Wallet-Erzeugung: %w", err)
	}
	key, err := identity.DeriveNodePrivateKeyFromSeed(words)
	if err != nil {
		return nil, fmt.Errorf("filestore: Schlüssel aus Seed: %w", err)
	}
	address, _ := identity.DeriveNodeAddressFromSeed(words) // Node-Wallet: 128 MiB, t=2 (unverändert)

	if err := os.MkdirAll(keyDir, 0o700); err != nil {
		return nil, fmt.Errorf("filestore: Verzeichnis anlegen: %w", err)
	}
	// Seed als Zeilen-getrennte Wörter speichern, nur für den Besitzer lesbar.
	content := strings.Join(words, "\n") + "\n"
	if err := dauerhaft.Schreiben(seedPath, []byte(content), 0o600); err != nil {
		return nil, fmt.Errorf("filestore: node.seed schreiben: %w", err)
	}
	_ = os.Chmod(seedPath, 0o600)

	return &NodeWalletInfo{
		Key:       key,
		Address:   address,
		SeedWords: words,
		Created:   true,
		FromSeed:  true,
	}, nil
}

// LoadOrCreateNodeWallet ist die exportierte Variante von loadOrCreateNodeWallet.
// Sie erlaubt es, die Node-Wallet UNABHÄNGIG vom FileStore zu laden/erzeugen —
// z.B. wenn ein Node keinen Speicher anbietet (Filesharing aus), aber trotzdem
// eine Identität zum Staken und für den Konsens braucht.
func LoadOrCreateNodeWallet(keyDir string) (*NodeWalletInfo, error) {
	return loadOrCreateNodeWallet(keyDir)
}

// LoadOrCreateNodePQSeed liefert den Seed für den ML-DSA-Schlüssel dieses
// Nodes (R957, zweite Unterschrift unter Blöcken und Node-Transaktionen).
// Aus node.seed, wenn die Wörter im Klartext vorliegen – dann ist der Schlüssel
// mit denselben Wörtern wiederherstellbar. Sonst (verschlüsselte Seed, alter
// Hex-Schlüssel, konfigurierter Schlüssel) aus der Datei node.pq, die beim
// ersten Mal zufällig erzeugt wird und MITGESICHERT werden muss: Ist einmal
// ein Schlüssel auf der Chain hinterlegt, kommt die Node-Wallet ohne ihn
// nicht mehr an ihr Guthaben.
func LoadOrCreateNodePQSeed(keyDir string) (seed []byte, ausDatei bool, err error) {
	if keyDir == "" {
		return nil, false, fmt.Errorf("filestore: kein Verzeichnis für node.pq")
	}
	pqPath := filepath.Join(keyDir, "node.pq")
	if raw, err := os.ReadFile(pqPath); err == nil {
		b, derr := hexDecode32(strings.TrimSpace(string(raw)))
		if derr != nil {
			return nil, true, fmt.Errorf("filestore: node.pq unlesbar: %w", derr)
		}
		return b, true, nil
	}
	if raw, err := os.ReadFile(filepath.Join(keyDir, nodeSeedFile)); err == nil {
		if words := strings.Fields(string(raw)); len(words) >= 12 {
			s, derr := identity.DerivePQSeed(words)
			if derr == nil {
				// Festhalten: Wird node.seed später verschlüsselt (und der
				// Klartext entfernt), muss der Schlüssel derselbe bleiben.
				_ = dauerhaft.Schreiben(pqPath, []byte(hex.EncodeToString(s)+"\n"), 0o600)
			}
			return s, false, derr
		}
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, true, err
	}
	if err := os.MkdirAll(keyDir, 0o700); err != nil {
		return nil, true, err
	}
	if err := dauerhaft.Schreiben(pqPath, []byte(hex.EncodeToString(b)+"\n"), 0o600); err != nil {
		return nil, true, fmt.Errorf("filestore: node.pq schreiben: %w", err)
	}
	return b, true, nil
}

func hexDecode32(s string) ([]byte, error) {
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 32 {
		return nil, fmt.Errorf("32 Bytes hex erwartet")
	}
	return b, nil
}
