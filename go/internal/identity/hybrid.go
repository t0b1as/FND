package identity

// Hybrider Schlüsselaustausch X25519 + ML-KEM-768 (R963).
//
// Bisher hing die Vertraulichkeit der Nachrichten allein an X25519. Wer heute
// den Verkehr mitschneidet und später die Kurve bricht, läse alles nach. Darum
// zusätzlich ML-KEM-768 (FIPS 203): Der Absender kapselt ein zweites Geheimnis
// an den ML-KEM-Schlüssel des Empfängers; der Nachrichtenschlüssel entsteht aus
// BEIDEN Geheimnissen. Ein Angreifer muss beide Verfahren brechen.
//
// Der ML-KEM-Schlüssel wird wie der X25519-Schlüssel aus dem Konto-Seed
// abgeleitet (eigener Ableitungstext) – er ist auf jedem Gerät derselbe und
// braucht keine eigene Ablage.

import (
	"crypto/mlkem"
	"encoding/hex"
	"errors"
	"strings"
	"sync"

	"lukechampine.com/blake3"
)

const (
	mlkemSeedText  = "fundus 2026-12 konto ml-kem-768 seed v1"
	hybridKeyText  = "fundus 2026-12 hybrid x25519+ml-kem-768 nachrichtenschluessel v1"
	MLKEMPubBytes  = mlkem.EncapsulationKeySize768 // 1184
	mlkemCiphBytes = mlkem.CiphertextSize768       // 1088
)

func (id *Identity) mlkemKey() (*mlkem.DecapsulationKey768, error) {
	if id == nil || len(id.ed25519Key) == 0 {
		return nil, errors.New("identity: kein Schlüssel")
	}
	seed := make([]byte, mlkem.SeedSize)
	blake3.DeriveKey(seed, mlkemSeedText, id.ed25519Key.Seed())
	return mlkem.NewDecapsulationKey768(seed)
}

var (
	kemPubMu    sync.Mutex
	kemPubCache = map[string]string{} // Ed25519-Schlüssel (hex) → ML-KEM-Schlüssel (hex)
)

// MLKEMPublicKeyHex: öffentlicher ML-KEM-768-Schlüssel dieses Kontos (hex).
func (id *Identity) MLKEMPublicKeyHex() string {
	if id == nil {
		return ""
	}
	kemPubMu.Lock()
	h, ok := kemPubCache[id.PublicKeyHex]
	kemPubMu.Unlock()
	if ok {
		return h
	}
	dk, err := id.mlkemKey()
	if err != nil {
		return ""
	}
	h = hex.EncodeToString(dk.EncapsulationKey().Bytes())
	kemPubMu.Lock()
	if len(kemPubCache) > 2000 {
		kemPubCache = map[string]string{}
	}
	kemPubCache[id.PublicKeyHex] = h
	kemPubMu.Unlock()
	return h
}

func mlkemPubAus(h string) (*mlkem.EncapsulationKey768, error) {
	b, err := hex.DecodeString(strings.TrimSpace(h))
	if err != nil || len(b) != MLKEMPubBytes {
		return nil, errors.New("identity: ML-KEM-Schlüssel muss 1184 Bytes (hex) sein")
	}
	return mlkem.NewEncapsulationKey768(b)
}

// MLKEMPubValid prüft Form und Inhalt eines öffentlichen ML-KEM-Schlüssels.
func MLKEMPubValid(h string) bool {
	_, err := mlkemPubAus(h)
	return err == nil
}

// KeydirKEMText: Was das Konto unterschreibt, wenn es seinen ML-KEM-Schlüssel
// ins Verzeichnis stellt (bindet ihn an Konto UND X25519-Schlüssel).
func KeydirKEMText(fid, x25519Hex, kemHex string) []byte {
	return []byte(strings.ToLower(fid) + "|" + strings.ToLower(x25519Hex) + "|ml-kem-768|" + strings.ToLower(kemHex))
}

func hybridKey(ecdh, ss, ct []byte) []byte {
	m := make([]byte, 0, len(ecdh)+len(ss)+len(ct))
	m = append(append(append(m, ecdh...), ss...), ct...)
	k := make([]byte, 32)
	blake3.DeriveKey(k, hybridKeyText, m)
	return k
}

// HybridSeal: Schlüssel für eine Nachricht an (X25519, ML-KEM) des Empfängers.
// kemHex geht mit der Nachricht mit.
func (id *Identity) HybridSeal(theirX25519Hex, theirKEMHex string) (key []byte, kemHex string, err error) {
	ek, err := mlkemPubAus(theirKEMHex)
	if err != nil {
		return nil, "", err
	}
	ecdh, err := id.ECDHSharedSecret(theirX25519Hex)
	if err != nil {
		return nil, "", err
	}
	ss, ct := ek.Encapsulate()
	return hybridKey(ecdh, ss, ct), hex.EncodeToString(ct), nil
}

// HybridOpen: Gegenstück – Schlüssel aus dem X25519-Schlüssel des Absenders und
// dem mitgeschickten ML-KEM-Kapsel-Text.
func (id *Identity) HybridOpen(theirX25519Hex, kemHex string) ([]byte, error) {
	ct, err := hex.DecodeString(strings.TrimSpace(kemHex))
	if err != nil || len(ct) != mlkemCiphBytes {
		return nil, errors.New("identity: ML-KEM-Kapsel ungültig")
	}
	dk, err := id.mlkemKey()
	if err != nil {
		return nil, err
	}
	ss, err := dk.Decapsulate(ct)
	if err != nil {
		return nil, err
	}
	ecdh, err := id.ECDHSharedSecret(theirX25519Hex)
	if err != nil {
		return nil, err
	}
	return hybridKey(ecdh, ss, ct), nil
}
