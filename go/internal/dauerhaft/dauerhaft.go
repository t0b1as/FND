// Package dauerhaft schreibt Dateien so, dass ein harter Stromausfall sie
// nicht beschädigt (R989).
//
// Vorher wurden viele Bestandsdateien direkt überschrieben (halbe Datei nach
// einem Abbruch) oder zwar umbenannt, aber nie auf den Datenträger gezwungen.
// Bei einer NEUEN Datei kann dann nach einem Stromausfall der Name da sein,
// der Inhalt aber fehlen.
package dauerhaft

import (
	"os"
	"path/filepath"
)

// Schreiben legt die Daten neben dem Ziel ab, zwingt sie auf den Datenträger
// und benennt dann um: Es gilt immer die alte oder die neue Fassung.
func Schreiben(pfad string, daten []byte, rechte os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(pfad), "."+filepath.Base(pfad)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	weg := func(err error) error {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if _, err := f.Write(daten); err != nil {
		return weg(err)
	}
	if err := f.Sync(); err != nil {
		return weg(err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	// exFAT/NTFS kennen keine Rechte – dort schlägt Chmod folgenlos fehl.
	_ = os.Chmod(tmp, rechte)
	if err := os.Rename(tmp, pfad); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// UnlesbarBeiseite hebt eine nicht lesbare Bestandsdatei auf, bevor sie mit
// einem leeren Stand überschrieben wird. Liefert den neuen Namen.
func UnlesbarBeiseite(pfad string) string {
	ziel := pfad + ".unlesbar"
	if os.Rename(pfad, ziel) != nil {
		return ""
	}
	return ziel
}
