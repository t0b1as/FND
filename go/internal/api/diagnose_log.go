package api

// Warnungen und Fehler des Nodes für die Diagnose mitschreiben (R979): ein
// kleiner Ringspeicher hinter dem Logger, damit man sie in der Oberfläche sieht
// und nicht erst per SSH im Journal suchen muss.

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap/zapcore"
)

type diagLogZeile struct {
	T     int64  `json:"t"`
	Stufe string `json:"stufe"`
	Text  string `json:"text"`
}

var (
	diagLogMu    sync.Mutex
	diagLogRing  []diagLogZeile
	diagLogZahl  int
	diagLogGroes = 150
)

type diagLogCore struct{ felder []zapcore.Field }

// DiagnoseLogCore: mit zapcore.NewTee neben den eigentlichen Logger hängen.
func DiagnoseLogCore() zapcore.Core { return diagLogCore{} }

func (c diagLogCore) Enabled(l zapcore.Level) bool { return l >= zapcore.WarnLevel }
func (c diagLogCore) With(f []zapcore.Field) zapcore.Core {
	return diagLogCore{felder: append(append([]zapcore.Field(nil), c.felder...), f...)}
}
func (c diagLogCore) Check(e zapcore.Entry, ce *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	if c.Enabled(e.Level) {
		return ce.AddCore(e, c)
	}
	return ce
}
func (c diagLogCore) Sync() error { return nil }
func (c diagLogCore) Write(e zapcore.Entry, f []zapcore.Field) error {
	enc := zapcore.NewMapObjectEncoder()
	for _, x := range append(append([]zapcore.Field(nil), c.felder...), f...) {
		x.AddTo(enc)
	}
	teile := make([]string, 0, len(enc.Fields))
	for k, v := range enc.Fields {
		teile = append(teile, k+"="+truncate(fmt.Sprint(v), 160))
	}
	sort.Strings(teile)
	text := e.Message
	if len(teile) > 0 {
		text += "  " + strings.Join(teile, " ")
	}
	diagLogMu.Lock()
	diagLogZahl++
	diagLogRing = append(diagLogRing, diagLogZeile{T: time.Now().Unix(), Stufe: e.Level.String(), Text: truncate(text, 500)})
	if len(diagLogRing) > diagLogGroes {
		diagLogRing = diagLogRing[len(diagLogRing)-diagLogGroes:]
	}
	diagLogMu.Unlock()
	return nil
}

// DiagnoseLog: die letzten Warnungen/Fehler (neueste zuletzt) und ihre Gesamtzahl seit dem Start.
func DiagnoseLog() ([]diagLogZeile, int) {
	diagLogMu.Lock()
	defer diagLogMu.Unlock()
	return append([]diagLogZeile(nil), diagLogRing...), diagLogZahl
}
