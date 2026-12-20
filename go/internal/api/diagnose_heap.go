package api

// Wer im Node verbraucht den Speicher – und was dauert beim Start? (R982)
//
//   - diagHeapTop: Stichprobe der Go-Laufzeit (jede ~512 KB Belegung wird
//     vermerkt), zusammengefasst nach der Stelle im Programm, die belegt hat.
//   - Speicherabbild: Nähert sich der Node der Bremse seines Dienstes, legt er
//     einmal je Lauf ein Abbild (pprof) unter <DataDir>/diagnose/ ab – das
//     lässt sich nachträglich genau auswerten.
//   - DiagnosePhase: Zeitmarken des Starts (Speicher, Netz, Chain, …).

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"sort"
	"strings"
	"sync"
	"time"
)

type diagHeapZeile struct {
	Stelle string  `json:"stelle"`
	MB     float64 `json:"mb"`
	Stueck int64   `json:"stueck"`
}

// diagStelle: die erste Stelle des Aufrufwegs, die zum Fundus-Programm oder
// einer eingebundenen Bibliothek gehört (nicht zur Go-Laufzeit), plus Aufrufer.
func diagStelle(stk []uintptr) string {
	frames := runtime.CallersFrames(stk)
	var namen []string
	for {
		f, mehr := frames.Next()
		n := f.Function
		if n != "" && !strings.HasPrefix(n, "runtime.") && !strings.HasPrefix(n, "runtime/") {
			n = strings.TrimPrefix(n, "github.com/fundus/node/internal/")
			n = strings.TrimPrefix(n, "github.com/fundus/node/")
			namen = append(namen, n)
			if len(namen) == 3 {
				break
			}
		}
		if !mehr {
			break
		}
	}
	if len(namen) == 0 {
		return "(Go-Laufzeit)"
	}
	return strings.Join(namen, " ← ")
}

func diagHeapTop(n int) []diagHeapZeile {
	var recs []runtime.MemProfileRecord
	anz, _ := runtime.MemProfile(nil, true)
	for i := 0; i < 3; i++ {
		recs = make([]runtime.MemProfileRecord, anz+50)
		var ok bool
		if anz, ok = runtime.MemProfile(recs, true); ok {
			recs = recs[:anz]
			break
		}
		recs = nil
	}
	summe := map[string]*diagHeapZeile{}
	for i := range recs {
		r := &recs[i]
		if r.InUseBytes() <= 0 {
			continue
		}
		s := diagStelle(r.Stack())
		z := summe[s]
		if z == nil {
			z = &diagHeapZeile{Stelle: s}
			summe[s] = z
		}
		z.MB += float64(r.InUseBytes()) / (1 << 20)
		z.Stueck += r.InUseObjects()
	}
	out := make([]diagHeapZeile, 0, len(summe))
	for _, z := range summe {
		if z.MB >= 0.5 {
			z.MB = float64(int(z.MB*10+0.5)) / 10
			out = append(out, *z)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].MB != out[j].MB {
			return out[i].MB > out[j].MB
		}
		return out[i].Stelle < out[j].Stelle
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

var diagAbbildEinmal sync.Once

// diagSpeicherAbbild: einmal je Lauf, wenn es eng wird.
func (s *Server) diagSpeicherAbbild(p diagProbe) {
	eng := p.BremseMB > 0 && p.DienstMB*100 >= p.BremseMB*85 ||
		diagGoGrenzeMB > 0 && p.NodeMB*100 >= diagGoGrenzeMB*110
	if !eng || s.cfg == nil || s.cfg.DataDir == "" {
		return
	}
	diagAbbildEinmal.Do(func() {
		dir := filepath.Join(s.cfg.DataDir, "diagnose")
		if os.MkdirAll(dir, 0o700) != nil {
			return
		}
		// höchstens drei aufbewahren
		if alt, _ := filepath.Glob(filepath.Join(dir, "speicher-*.pprof")); len(alt) >= 3 {
			sort.Strings(alt)
			for _, a := range alt[:len(alt)-2] {
				_ = os.Remove(a)
			}
		}
		name := filepath.Join(dir, "speicher-"+time.Now().Format("20060102-150405")+".pprof")
		f, err := os.Create(name)
		if err != nil {
			return
		}
		_ = pprof.Lookup("heap").WriteTo(f, 0)
		_ = f.Close()
		txt := fmt.Sprintf("Node %d MB, Dienst %d von %d MB\n", p.NodeMB, p.DienstMB, p.BremseMB)
		for _, z := range diagHeapTop(25) {
			txt += fmt.Sprintf("%8.1f MB  %8d  %s\n", z.MB, z.Stueck, z.Stelle)
		}
		_ = os.WriteFile(strings.TrimSuffix(name, ".pprof")+".txt", []byte(txt), 0o600)
		if s.log != nil {
			s.log.Warn("Speicher wird eng – Abbild abgelegt: " + name)
		}
	})
}

// ── Zeitmarken des Starts ────────────────────────────────────────────────────

type diagPhase struct {
	Name string  `json:"name"`
	Sek  float64 `json:"sek"` // Dauer dieses Abschnitts
}

var (
	diagPhasenMu   sync.Mutex
	diagPhasen     []diagPhase
	diagPhaseZuvor = processStart
)

// DiagnosePhase: nach jedem Abschnitt des Starts aufrufen.
func DiagnosePhase(name string) {
	diagPhasenMu.Lock()
	defer diagPhasenMu.Unlock()
	jetzt := time.Now()
	d := jetzt.Sub(diagPhaseZuvor).Seconds()
	diagPhaseZuvor = jetzt
	if len(diagPhasen) < 40 {
		diagPhasen = append(diagPhasen, diagPhase{Name: name, Sek: float64(int(d*10+0.5)) / 10})
	}
}

func diagPhasenLesen() []diagPhase {
	diagPhasenMu.Lock()
	defer diagPhasenMu.Unlock()
	return append([]diagPhase(nil), diagPhasen...)
}
