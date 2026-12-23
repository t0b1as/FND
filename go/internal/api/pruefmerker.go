package api

// Schon geprüfte Unterschriften (R995). Ob eine Unterschrift stimmt, hängt nur
// von den Bytes ab – einmal rechnen genügt. Der Schlüssel ist die Prüfsumme
// über ALLES, was in die Prüfung eingeht; ändert sich ein Byte, wird neu geprüft.

import (
	"crypto/sha256"
	"encoding/binary"
	"sync"
)

const pruefMerkerMax = 20000 // je Hälfte; zusammen rund 3 MB

type pruefMerker struct {
	mu       sync.Mutex
	neu, alt map[[32]byte]bool
}

var geprueft pruefMerker

func (m *pruefMerker) frage(rechnen func() bool, teile ...string) bool {
	h := sha256.New()
	var l [8]byte
	for _, t := range teile { // mit Länge, damit sich Teile nicht verschieben lassen
		binary.BigEndian.PutUint64(l[:], uint64(len(t)))
		h.Write(l[:])
		h.Write([]byte(t))
	}
	var k [32]byte
	h.Sum(k[:0])
	m.mu.Lock()
	v, da := m.neu[k]
	if !da {
		v, da = m.alt[k]
	}
	m.mu.Unlock()
	if !da {
		v = rechnen()
	}
	m.mu.Lock()
	if m.neu == nil || len(m.neu) >= pruefMerkerMax {
		m.alt, m.neu = m.neu, make(map[[32]byte]bool)
	}
	m.neu[k] = v
	m.mu.Unlock()
	return v
}
