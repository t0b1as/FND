package update

import (
	"encoding/hex"
	"os"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/crypto"
)

func TestManifestPQR958(t *testing.T) {
	alt, altAuth, altDatei := ReleasePQPublic, signatureAuthority, releasePQDatei
	defer func() { ReleasePQPublic, signatureAuthority, releasePQDatei = alt, altAuth, altDatei }()
	releasePQDatei = "" // R964: der fest eingetragene Schlüssel gilt in diesem Test nicht
	priv, _ := crypto.GenerateKey()
	signatureAuthority = fundusAddress(&priv.PublicKey)
	zip := t.TempDir() + "/f.zip"
	if err := os.WriteFile(zip, []byte("inhalt"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := CreateManifest("R999", "test", "https://example.invalid/f.zip", zip, hex.EncodeToString(crypto.FromECDSA(priv)))
	if err != nil {
		t.Fatal(err)
	}
	// ohne verankerten Schlüssel: wie bisher
	ReleasePQPublic = ""
	if PinnedPQPublic() != "" {
		t.Skip("release_pq.pub ist belegt")
	}
	if err := m.Verify(); err != nil {
		t.Fatal(err)
	}
	seed, fremd := strings.Repeat("11", 32), strings.Repeat("22", 32)
	pub, err := PQPublicFromSeed(seed)
	if err != nil || len(pub) != 2*pqPubLen {
		t.Fatal(err, len(pub))
	}
	// verankert: secp256k1 allein reicht nicht mehr
	ReleasePQPublic = pub
	if m.Verify() == nil {
		t.Fatal("Manifest ohne ML-DSA-Unterschrift angenommen")
	}
	_ = m.SignPQ(fremd)
	if m.Verify() == nil {
		t.Fatal("fremde ML-DSA-Unterschrift angenommen")
	}
	if err := m.SignPQ(seed); err != nil {
		t.Fatal(err)
	}
	if err := m.Verify(); err != nil {
		t.Fatal(err)
	}
	// anderes Release mit derselben Unterschrift
	m2 := *m
	m2.NodeArgon2 = strings.Repeat("ab", 32)
	if m2.VerifyPQ(pub) == nil {
		t.Fatal("ML-DSA-Unterschrift gilt für anderen Inhalt")
	}
	// ML-DSA stimmt, secp256k1 nicht → abgelehnt
	m3 := *m
	m3.Signature = "0x" + strings.Repeat("00", 65)
	if m3.Verify() == nil {
		t.Fatal("ohne gültige secp256k1-Unterschrift angenommen")
	}
}

// R964: Der fest eingetragene Release-Schlüssel muss ein gültiger
// ML-DSA-65-Schlüssel sein – sonst nähme kein Node mehr ein Update an.
func TestEingetragenerSchluesselR964(t *testing.T) {
	alt := ReleasePQPublic
	defer func() { ReleasePQPublic = alt }()
	ReleasePQPublic = ""
	p := PinnedPQPublic()
	if p == "" {
		t.Fatal("release_pq.pub ist leer")
	}
	if _, err := pqPublicAus(p); err != nil {
		t.Fatal(err)
	}
}
