package update

// Quantensichere Unterschrift der Update-Manifeste (R958).
//
// Ein Update bringt Programmcode auf jeden Node (der Helper installiert ihn als
// root). Bisher hing das allein an secp256k1: Wer die Kurve bricht, errechnet
// aus dem öffentlichen Schlüssel der Release-Signatur den privaten und kann
// eigene Updates unterschreiben. Darum zusätzlich ML-DSA-65 – beide
// Unterschriften müssen stimmen.
//
// Der öffentliche ML-DSA-Schlüssel ist im Programm verankert: beim Bauen des
// Releases (push-release.ps1, -ldflags -X …ReleasePQPublic=…) oder über die
// Datei release_pq.pub. Ist keiner verankert (lokal gebautes Programm), gilt
// wie bisher nur secp256k1. Der geheime Seed liegt neben dem secp256k1-
// Schlüssel in der Schlüsseldatei (FUNDUS_RELEASE_PQ_SEED) – er ist NICHT aus
// jenem abgeleitet.

import (
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/fundus/node/internal/mldsa"
)

// ReleasePQPublic: öffentlicher ML-DSA-65-Schlüssel der Releases (hex, 1952
// Byte). Vom Release-Skript beim Bauen gesetzt.
var ReleasePQPublic string

//go:embed release_pq.pub
var releasePQDatei string

const (
	pqUpdateCtx = "fundus-update-v1"
	pqPubLen    = 1952
)

// PinnedPQPublic liefert den verankerten Schlüssel (hex) oder "".
func PinnedPQPublic() string {
	if p := strings.ToLower(strings.TrimSpace(ReleasePQPublic)); p != "" {
		return p
	}
	return strings.ToLower(strings.TrimSpace(releasePQDatei))
}

func pqPublicAus(pubHex string) (*mldsa.PublicKey, error) {
	b, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(pubHex), "0x"))
	if err != nil || len(b) != pqPubLen {
		return nil, errors.New("update: ML-DSA-Schlüssel muss 1952 Bytes (hex) sein")
	}
	return mldsa.NewPublicKey65(b)
}

// PQPublicFromSeed: öffentlicher Schlüssel (hex) zum Seed (hex, 32 Byte).
func PQPublicFromSeed(seedHex string) (string, error) {
	k, err := pqKeyAus(seedHex)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(k.PublicKey().Bytes()), nil
}

func pqKeyAus(seedHex string) (*mldsa.PrivateKey, error) {
	b, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(seedHex), "0x"))
	if err != nil || len(b) != 32 {
		return nil, errors.New("update: ML-DSA-Seed muss 32 Bytes (hex) sein")
	}
	return mldsa.NewPrivateKey65(b)
}

// SignPQ setzt die ML-DSA-Unterschrift des Manifests.
func (m *Manifest) SignPQ(seedHex string) error {
	k, err := pqKeyAus(seedHex)
	if err != nil {
		return err
	}
	sig, err := mldsa.Sign(k, []byte(m.SigningPayload()), pqUpdateCtx)
	if err != nil {
		return err
	}
	m.PQSignature = hex.EncodeToString(sig)
	return nil
}

// VerifyPQ prüft die ML-DSA-Unterschrift gegen pubHex.
func (m *Manifest) VerifyPQ(pubHex string) error {
	pk, err := pqPublicAus(pubHex)
	if err != nil {
		return err
	}
	if m.PQSignature == "" {
		return errors.New("update: Manifest ohne ML-DSA-Unterschrift – dieser Node nimmt nur doppelt unterschriebene Updates an")
	}
	sig, err := hex.DecodeString(strings.TrimPrefix(m.PQSignature, "0x"))
	if err != nil {
		return fmt.Errorf("update: ML-DSA-Unterschrift dekodieren: %w", err)
	}
	if err := mldsa.Verify(pk, []byte(m.SigningPayload()), sig, pqUpdateCtx); err != nil {
		return errors.New("update: ML-DSA-Unterschrift ungültig")
	}
	return nil
}
