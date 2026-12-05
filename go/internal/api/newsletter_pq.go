package api

// Newsletter-Siegel, quantensicherer Teil (R958): ML-KEM-768 (FIPS 203)
// zusätzlich zu X25519. Die versiegelten Adressen liegen auf allen Nodes –
// wer sie heute kopiert, soll sie auch nach einem Bruch der Kurve nicht lesen
// können.
//
// Schlüsseldatei und newsletter_herausgeber.pub tragen dafür ein zweites Feld:
//   newsletter-herausgeber.key:  <X25519 privat, 64 hex> <ML-KEM-Seed, 128 hex>
//   newsletter_herausgeber.pub:  <X25519 öffentlich, 64 hex> <ML-KEM-768, 2368 hex>
// Der ML-KEM-Seed ist eigener Zufall, nicht aus dem X25519-Schlüssel abgeleitet.

import (
	"crypto/mlkem"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
)

const nlSiegelV2 = "v2:"

func nlSchluesselV2(geheimX, geheimKEM, einmal, ct, pub []byte) []byte {
	h := sha256.New()
	h.Write([]byte("fundus-newsletter-v2"))
	h.Write(geheimX)
	h.Write(geheimKEM)
	h.Write(einmal)
	h.Write(ct)
	h.Write(pub)
	return h.Sum(nil)
}

// nlKEMSeedAus: ML-KEM-Seed (64 Byte hex) oder nil.
func nlKEMSeedAus(hexText string) []byte {
	b, err := hex.DecodeString(strings.TrimSpace(hexText))
	if err != nil || len(b) != mlkem.SeedSize {
		return nil
	}
	if _, err := mlkem.NewDecapsulationKey768(b); err != nil {
		return nil
	}
	return b
}

// nlKEMPubAus: zweites Feld einer Schlüsselzeile als öffentlicher ML-KEM-Schlüssel.
func nlKEMPubAus(text string) *mlkem.EncapsulationKey768 {
	f := strings.Fields(text)
	if len(f) < 2 {
		return nil
	}
	b, err := hex.DecodeString(f[1])
	if err != nil {
		return nil
	}
	ek, err := mlkem.NewEncapsulationKey768(b)
	if err != nil {
		return nil
	}
	return ek
}

// nlEigenerKEMSeed: ML-KEM-Seed dieses Nodes (Herausgeber) oder nil.
func (s *Server) nlEigenerKEMSeed() []byte {
	if s.cfg == nil || s.cfg.DataDir == "" {
		return nil
	}
	b, err := os.ReadFile(s.nlSchluesselPfad())
	if err != nil {
		return nil
	}
	f := strings.Fields(string(b))
	if len(f) < 2 {
		return nil
	}
	return nlKEMSeedAus(f[1])
}

func (s *Server) nlEigenerKEM() *mlkem.DecapsulationKey768 {
	seed := s.nlEigenerKEMSeed()
	if seed == nil {
		return nil
	}
	dk, err := mlkem.NewDecapsulationKey768(seed)
	if err != nil {
		return nil
	}
	return dk
}

// nlKEMPub: ML-KEM-Schlüssel des Herausgebers, an den versiegelt wird – zum
// selben Herausgeber wie nlHerausgeberPub (eingebaut, sonst der eigene).
func (s *Server) nlKEMPub() *mlkem.EncapsulationKey768 {
	if nlPubAus(nlHerausgeberEingebaut) != nil {
		return nlKEMPubAus(nlHerausgeberEingebaut)
	}
	if dk := s.nlEigenerKEM(); dk != nil {
		return dk.EncapsulationKey()
	}
	return nil
}
