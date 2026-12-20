package api

// Speichergrenze und Absturzbericht (R981).
//
// Befund am 71er (904 MB Arbeitsspeicher): Der Dienst läuft mit
// MemoryHigh=45 % (≈ 407 MB) und MemoryMax=75 % (≈ 678 MB). Der Node lag vor
// den Ausfällen bei 386–392 MB – genau an der ersten Grenze. Ab dort bremst
// das System den Prozess aus (er antwortet kaum noch), über der zweiten
// beendet es ihn. Ohne Vorgabe lässt Go den Speicher aber bis zum Doppelten
// des tatsächlich Gebrauchten wachsen, bevor es aufräumt.
//
//   - SpeicherGrenzeSetzen: sagt der Go-Laufzeit, unter welcher Marke sie
//     bleiben soll (80 % der ersten Grenze) – sie räumt dann früher auf,
//     statt in die Bremse zu laufen.
//   - Die Diagnose zeigt Grenzen, Verbrauch und wie oft gebremst wurde.
//   - Absturzbericht: Bricht der Node mit einem Programmfehler ab, landet die
//     Meldung in <DataDir>/absturz.log und steht nach dem Neustart in der
//     Diagnose. Fehlt sie nach einem unsauberen Ende, hat das System den
//     Prozess beendet.

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"

	"go.uber.org/zap"
)

var (
	diagAbsturzVorher string // Bericht des vorigen Laufs ("" = keiner)
	diagGoGrenzeMB    int    // gesetzte Marke der Go-Laufzeit
)

// DiagnoseAbsturzEinrichten: einmal beim Start, sobald das Datenverzeichnis bekannt ist.
func DiagnoseAbsturzEinrichten(dataDir string) {
	if dataDir == "" {
		return
	}
	p := filepath.Join(dataDir, "absturz.log")
	if b, err := os.ReadFile(p); err == nil && len(bytes.TrimSpace(b)) > 0 {
		_ = os.WriteFile(p+".vorher", b, 0o600)
		if len(b) > 8000 {
			b = b[:8000]
		}
		diagAbsturzVorher = strings.TrimSpace(string(b))
	}
	if f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil {
		_ = debug.SetCrashOutput(f, debug.CrashOptions{})
		_ = f.Close() // die Laufzeit hält ihre eigene Kopie offen
	}
}

// diagCgroup: Verzeichnis der Kontrollgruppe dieses Prozesses (cgroup v2), "" = unbekannt.
func diagCgroup() string {
	b, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return ""
	}
	for _, z := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(z, "0::") {
			p := filepath.Join("/sys/fs/cgroup", strings.TrimSpace(z[3:]))
			if _, err := os.Stat(filepath.Join(p, "memory.current")); err == nil {
				return p
			}
		}
	}
	return ""
}

// diagCgroupMB: Wert einer Datei der Kontrollgruppe in MB (-1 = unbekannt, 0 = "max"/keine Grenze).
func diagCgroupMB(dir, datei string) int {
	if dir == "" {
		return -1
	}
	b, err := os.ReadFile(filepath.Join(dir, datei))
	if err != nil {
		return -1
	}
	t := strings.TrimSpace(string(b))
	if t == "max" {
		return 0
	}
	n, err := strconv.ParseInt(t, 10, 64)
	if err != nil {
		return -1
	}
	return int(n >> 20)
}

// diagCgroupEreignisse: Zähler aus memory.events ("high 12", "oom_kill 1" …).
func diagCgroupEreignisse(dir string) map[string]int {
	out := map[string]int{}
	if dir == "" {
		return out
	}
	b, err := os.ReadFile(filepath.Join(dir, "memory.events"))
	if err != nil {
		return out
	}
	for _, z := range strings.Split(string(b), "\n") {
		if f := strings.Fields(z); len(f) == 2 {
			out[f[0]], _ = strconv.Atoi(f[1])
		}
	}
	return out
}

// speicherZielMB: Marke für die Go-Laufzeit aus Dienstgrenze und Arbeitsspeicher.
func speicherZielMB(hochMB, maxMB, gesamtMB int) int {
	ziel := 0
	switch {
	case hochMB > 0:
		ziel = hochMB * 80 / 100
	case maxMB > 0:
		ziel = maxMB * 60 / 100
	case gesamtMB > 0 && gesamtMB <= 4200: // kleine Rechner ohne Dienstgrenze
		ziel = gesamtMB * 40 / 100
	}
	if ziel > 0 && ziel < 192 {
		ziel = 192
	}
	return ziel
}

// SpeicherGrenzeSetzen: beim Start. Lässt eine vom Betreiber gesetzte
// GOMEMLIMIT-Vorgabe unangetastet.
func SpeicherGrenzeSetzen(log *zap.Logger) {
	if os.Getenv("GOMEMLIMIT") != "" {
		return
	}
	cg := diagCgroup()
	hoch, max := diagCgroupMB(cg, "memory.high"), diagCgroupMB(cg, "memory.max")
	gesamt := diagZahl("/proc/meminfo", "MemTotal") / 1024
	ziel := speicherZielMB(hoch, max, gesamt)
	if ziel <= 0 {
		return
	}
	debug.SetMemoryLimit(int64(ziel) << 20)
	diagGoGrenzeMB = ziel
	if log != nil {
		log.Info("Speichermarke für die Go-Laufzeit gesetzt", zap.Int("ziel_mb", ziel),
			zap.Int("dienst_bremse_mb", hoch), zap.Int("dienst_grenze_mb", max), zap.Int("arbeitsspeicher_mb", gesamt))
	}
}
