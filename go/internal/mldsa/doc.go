// Package mldsa ist ML-DSA (FIPS 204), das quantensichere Signaturverfahren.
//
// Unveränderte Kopie von crypto/internal/fips140/mldsa aus Go 1.26 (Copyright
// The Go Authors, BSD-Lizenz, siehe LICENSE.go.txt) – dort intern und nicht
// importierbar. Angepasst sind nur die Importe: öffentliches crypto/sha3,
// crypto/subtle, crypto/rand statt der FIPS-internen Pakete; die FIPS-
// Selbsttests beim Start entfallen (sie laufen hier als gewöhnliche Tests).
// Sobald Go ein öffentliches crypto/mldsa hat, kann dieses Paket weg.
//
// Fundus nutzt ML-DSA-65 für die Chain (R957): Schlüssel 1952 Byte,
// Unterschrift 3309 Byte.
package mldsa
