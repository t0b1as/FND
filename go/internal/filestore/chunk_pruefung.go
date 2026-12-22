package filestore

// R989: Prüfung von Chunk-Kennungen und -Inhalten.

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"go.uber.org/zap"
)

const manifestVorsatz = "manifest_"

// chunkKennungGueltig: 64 Hex-Zeichen (klein), bei Manifesten mit Vorsatz.
// Alles andere – kurze Kennungen, Schrägstriche, „..“ – wird abgewiesen: Die
// Kennung kommt auch von fremden Nodes und wird zum Dateinamen.
func chunkKennungGueltig(k string) bool {
	k = strings.TrimPrefix(k, manifestVorsatz)
	if len(k) != 64 {
		return false
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// chunkInhaltPasst: Bei Chunks muss BLAKE3(Inhalt) die Kennung sein. Ein
// Manifest trägt die Kennung der DATEI; dort muss es lesbar sein und sich auf
// genau diese Datei beziehen.
func chunkInhaltPasst(kennung string, daten []byte) bool {
	if datei, ok := strings.CutPrefix(kennung, manifestVorsatz); ok {
		var m FileManifest
		return json.Unmarshal(daten, &m) == nil && strings.EqualFold(m.ContentHash, datei)
	}
	h := blake3Sum256(daten)
	return hex.EncodeToString(h[:]) == kennung
}

// chunkVerwerfen nimmt eine beschädigte Kopie aus dem Bestand. Die Verweise
// (chunkRefs) bleiben: Wird der Chunk neu geholt, gehört er wieder dazu.
func (fs *FileStore) chunkVerwerfen(kennung, pfad string, groesse int64) {
	if err := os.Remove(pfad); err != nil && !os.IsNotExist(err) {
		return
	}
	fs.mu.Lock()
	if _, da := fs.chunks[kennung]; da {
		delete(fs.chunks, kennung)
		if fs.used -= groesse; fs.used < 0 {
			fs.used = 0
		}
	}
	fs.mu.Unlock()
	fs.chunkGeprueft.Delete(kennung)
	if fs.log != nil {
		fs.log.Warn("Beschädigter Chunk entfernt – wird bei Bedarf aus dem Netz geholt",
			zap.String("chunk", kennung[:16]), zap.Int64("bytes", groesse))
	}
}

// chunkGroessePruefen: Ist der Chunk schon da, aber mit anderer Länge, ist die
// Kopie beschädigt.
func (fs *FileStore) chunkGroessePruefen(kennung string, soll int64) {
	if strings.HasPrefix(kennung, manifestVorsatz) {
		return // Manifeste derselben Datei können verschieden lang sein
	}
	fs.mu.RLock()
	vol, da := fs.chunks[kennung]
	fs.mu.RUnlock()
	if !da {
		return
	}
	pfad := filepath.Join(vol, "chunks", kennung[:2], kennung)
	fi, err := os.Stat(pfad)
	if os.IsNotExist(err) {
		// Datei weg, obwohl das Laufwerk da ist: Eintrag streichen, sonst gälte
		// der Chunk für immer als vorhanden.
		if _, verr := os.Stat(filepath.Join(vol, "chunks")); verr == nil {
			fs.chunkVerwerfen(kennung, pfad, soll)
		}
		return
	}
	if err != nil || fi.Size() == soll {
		return
	}
	fs.chunkVerwerfen(kennung, pfad, fi.Size())
}
