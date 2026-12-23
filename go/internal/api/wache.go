package api

// Wache (R994): Meldet von selbst, wenn ein Validator fehlt, dieser Node allein
// weiterbaut oder das Netzteil zu schwach ist.
//
// Anlass: Ein Validator baute fast zwei Tage allein weiter, ein zweiter hing in
// einem Gastnetz – beides fiel erst auf, als nichts mehr ging.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fundus/node/internal/chain"
	"go.uber.org/zap"
)

const (
	wacheTakt     = 5 * time.Minute
	wacheBloecke  = 240 // 20 Minuten bei vollem Takt, mehr wenn einer fehlt
	wacheErinnern = 24 * time.Hour
)

type wacheBefund struct {
	Art    string // Schlüssel des Vorfalls
	Titel  string
	Text   string
	Melden bool // dieser Node verschickt die Meldung
}

type wacheOffen struct {
	Runden   int    `json:"runden"`
	Gemeldet int64  `json:"gemeldet"`
	Titel    string `json:"titel"`
}

type wacheStand struct {
	Namen map[string]string     `json:"namen"` // Validator-Adresse → Name des Pi
	Offen map[string]wacheOffen `json:"offen"`
}

var (
	wacheMu      sync.Mutex
	wacheAktuell []wacheBefund
	wacheDaten   = wacheStand{Namen: map[string]string{}, Offen: map[string]wacheOffen{}}
	wacheEinmal  sync.Once
	wacheWo      map[string]string // Validator → Peer-ID, nur wer in dieser Runde geantwortet hat (R996)
)

func dauerText(sek int64) string {
	switch {
	case sek < 5400:
		return fmt.Sprintf("%d Minuten", (sek+30)/60)
	case sek < 48*3600:
		return fmt.Sprintf("%d Stunden", (sek+1800)/3600)
	}
	return fmt.Sprintf("%d Tagen", (sek+43200)/86400)
}

// wacheChain: Was sagt die Chain über die Validatoren? wer liefert den Namen.
func wacheChain(b chain.Beteiligung, wer func(chain.Address) string, jetzt int64) []wacheBefund {
	if len(b.Validatoren) < 2 || b.Anzahl < wacheBloecke {
		return nil
	}
	selbst, aktiv := false, []string{}
	for _, v := range b.Validatoren {
		selbst = selbst || v == b.Selbst
		if b.Bloecke[v] > 0 {
			aktiv = append(aktiv, v.Hex())
		}
	}
	if alter := jetzt - b.KopfZeit; alter > 900 {
		return []wacheBefund{{Art: "stillstand", Titel: "Chain steht still",
			Text:   fmt.Sprintf("Seit %s kam kein neuer Block. Wahrscheinlich erreicht dieser Node die anderen nicht.", dauerText(alter)),
			Melden: true}}
	}
	if selbst && b.Bloecke[b.Selbst] == b.Anzahl {
		return []wacheBefund{{Art: "allein", Titel: "Node baut allein weiter",
			Text:   fmt.Sprintf("Seit mindestens %s baut nur dieser Node Blöcke (von %d Validatoren). Er erreicht die anderen nicht oder liegt auf einer eigenen Chain. Finden sie wieder zusammen, wird sein Teil der Chain womöglich verworfen – bis dahin besser nichts zahlen. Netzwerk und WLAN prüfen.", dauerText(b.SeitSek), len(b.Validatoren)),
			Melden: true}}
	}
	// Damit nicht jeder Node dasselbe meldet: nur der aktive Validator mit der
	// kleinsten Adresse verschickt, alle anderen zeigen es nur an.
	sort.Strings(aktiv)
	melder := len(aktiv) > 0 && aktiv[0] == b.Selbst.Hex()
	var l []wacheBefund
	for _, v := range b.Validatoren {
		if b.Bloecke[v] > 0 {
			continue
		}
		name := wer(v)
		if v == b.Selbst {
			l = append(l, wacheBefund{Art: "selbst", Titel: "Dieser Node baut keine Blöcke",
				Text:   fmt.Sprintf("Er ist Validator, hat aber seit mindestens %s keinen Block gebaut.", dauerText(b.SeitSek)),
				Melden: true})
			continue
		}
		l = append(l, wacheBefund{Art: "fehlt-" + v.Hex(), Titel: "Validator fehlt: " + name,
			Text:   fmt.Sprintf("%s hat seit mindestens %s keinen Block gebaut. Er ist aus, hängt in einem anderen Netz oder startet gerade. Solange er fehlt, entstehen Blöcke langsamer.", name, dauerText(b.SeitSek)),
			Melden: melder})
	}
	return l
}

func (s *Server) wachePfad() string { return filepath.Join(s.cfg.DataDir, "wache.json") }

func (s *Server) wacheName(a chain.Address) string {
	wacheMu.Lock()
	defer wacheMu.Unlock()
	if n := wacheDaten.Namen[strings.ToLower(a.Hex())]; n != "" {
		return n
	}
	h := a.Hex()
	return h[:min(len(h), 10)] + "…"
}

func (s *Server) wacheStarten() {
	if s.cfg == nil || s.cfg.DataDir == "" {
		return
	}
	wacheEinmal.Do(func() {
		if b, err := os.ReadFile(s.wachePfad()); err == nil {
			var d wacheStand
			if json.Unmarshal(b, &d) == nil && d.Namen != nil && d.Offen != nil {
				wacheDaten = d
			}
		}
		// Reste abgebrochener Druckaufträge: Nach einem Neustart kennt sie niemand mehr (R996).
		if l, _ := filepath.Glob(filepath.Join(s.cfg.DataDir, "druck-*")); len(l) > 0 {
			for _, d := range l {
				if fi, err := os.Stat(d); err == nil && fi.IsDir() {
					_ = os.RemoveAll(d)
				}
			}
		}
		go func() {
			time.Sleep(3 * time.Minute) // erst verbinden und aufholen lassen
			for {
				func() {
					defer func() { _ = recover() }()
					s.wacheRunde()
				}()
				time.Sleep(wacheTakt)
			}
		}()
	})
}

func (s *Server) wacheRunde() {
	s.wacheNamenLernen()
	var l []wacheBefund
	name, _ := os.Hostname()
	aktiv := map[string]bool{}
	bewertet := false
	if s.chain != nil {
		if hoeher := s.wacheRueckstand(); hoeher < 100 { // beim Aufholen nichts melden
			b := s.chain.BeteiligungLetzte(wacheBloecke)
			bewertet = b.Anzahl >= wacheBloecke
			for a := range b.Bloecke {
				aktiv["fehlt-"+a.Hex()] = true
			}
			l = wacheChain(b, s.wacheName, time.Now().Unix())
			for i := range l {
				if art := strings.TrimPrefix(l[i].Art, "fehlt-"); art != l[i].Art {
					wacheMu.Lock()
					pid := wacheWo[strings.ToLower(art)]
					wacheMu.Unlock()
					if pid == "" {
						continue
					}
					var hoehe uint64
					var anders, bekannt bool
					if p, ok := interface{}(s.node).(interface {
						PeerAst(string) (uint64, bool, bool)
					}); ok {
						hoehe, anders, bekannt = p.PeerAst(pid)
					}
					adr, _ := chain.AddressFromHex(art)
					l[i] = wacheErreichbar(l[i], s.wacheName(adr), hoehe, anders, bekannt, s.chain.Height())
					continue
				}
				if !strings.HasPrefix(l[i].Art, "fehlt-") { // betrifft diesen Pi: dazusagen, welcher es ist
					l[i].Titel += " (" + name + ")"
				}
			}
		}
	}
	if jetzt, _, _, bekannt := diagUnterspannung(); bekannt && jetzt {
		l = append(l, wacheBefund{Art: "strom", Titel: "Unterspannung: " + name,
			Text: "Das Netzteil liefert zu wenig. Das führt zu Abstürzen und kann die SD-Karte beschädigen. Netzteil und Kabel tauschen.", Melden: true})
	}
	// Entwarnung nur, wenn sie belegt ist: Ein Validator, der lange fehlt, fällt
	// aus dem Set – das heißt nicht, dass er wieder da ist.
	vorbei := func(art string) (weg, melden bool) {
		if art == "strom" {
			return true, true
		}
		if !bewertet {
			return false, false
		}
		return true, !strings.HasPrefix(art, "fehlt-") || aktiv[art]
	}
	for _, m := range wacheAbgleichen(l, time.Now(), vorbei) {
		if s.log != nil {
			s.log.Warn("Wache: "+m.Titel, zap.String("text", m.Text))
		}
		etikett := "wache-" + m.Art
		if !strings.HasPrefix(m.Art, "fehlt-") {
			etikett += "-" + name // sonst verdrängen sich die Meldungen zweier Pis
		}
		if fid := s.eigentuemerFID(); fid != "" {
			s.meldungVerteilen(fid, truncate(m.Titel, 76), truncate(m.Text, 290), "/settings#diagnose", truncate(etikett, 76))
		}
	}
	wacheMu.Lock()
	b, _ := json.Marshal(wacheDaten)
	wacheMu.Unlock()
	if os.WriteFile(s.wachePfad()+".tmp", b, 0o600) == nil {
		_ = os.Rename(s.wachePfad()+".tmp", s.wachePfad())
	}
}

// wacheAbgleichen führt die Vorfälle fort und liefert, was zu melden ist: beim
// zweiten Mal in Folge (kurze Aussetzer nicht), dann einmal am Tag, und
// Entwarnung, wenn ein gemeldeter Vorfall vorbei ist.
func wacheAbgleichen(l []wacheBefund, jetzt time.Time, vorbei func(string) (weg, melden bool)) (aus []wacheBefund) {
	wacheMu.Lock()
	defer wacheMu.Unlock()
	wacheAktuell = l
	da := map[string]bool{}
	for _, b := range l {
		da[b.Art] = true
		o := wacheDaten.Offen[b.Art]
		o.Runden++
		o.Titel = b.Titel
		if b.Melden && o.Runden >= 2 && jetzt.Unix()-o.Gemeldet >= int64(wacheErinnern/time.Second) {
			o.Gemeldet = jetzt.Unix()
			aus = append(aus, b)
		}
		wacheDaten.Offen[b.Art] = o
	}
	for art, o := range wacheDaten.Offen {
		if da[art] {
			continue
		}
		weg, melden := vorbei(art)
		if !weg {
			continue
		}
		delete(wacheDaten.Offen, art)
		if o.Gemeldet > 0 && melden {
			aus = append(aus, wacheBefund{Art: art, Titel: "Erledigt: " + o.Titel, Text: "Der Zustand ist wieder normal.", Melden: true})
		}
	}
	return aus
}

// wacheRueckstand: um wie viele Blöcke andere Nodes weiter sind.
func (s *Server) wacheRueckstand() uint64 {
	if p, ok := interface{}(s.node).(interface {
		MaxPeerHeight(time.Duration) (uint64, bool)
	}); ok {
		if h, da := p.MaxPeerHeight(10 * time.Minute); da && h > s.chain.Height() {
			return h - s.chain.Height()
		}
	}
	return 0
}

// wacheNamenLernen merkt sich, welcher Pi zu welcher Validator-Adresse gehört –
// solange er da ist. Fehlt er, lässt sich sonst nur die Adresse nennen.
func (s *Server) wacheNamenLernen() {
	merken := func(ni nodeInfo) {
		adr := strings.ToLower(strings.TrimSpace(ni.Validator))
		name := anruferName(ni.Name)
		if _, ok := chain.AddressFromHex(adr); !ok || name == "jemandem" {
			return
		}
		wacheMu.Lock()
		if _, da := wacheDaten.Namen[adr]; da || len(wacheDaten.Namen) < 200 {
			wacheDaten.Namen[adr] = name
		}
		wacheMu.Unlock()
	}
	merken(s.buildNodeInfo())
	wo := map[string]string{}
	defer func() {
		wacheMu.Lock()
		wacheWo = wo
		wacheMu.Unlock()
	}()
	if s.node == nil {
		return
	}
	for _, p := range s.node.Peers() {
		ctx, ab := context.WithTimeout(context.Background(), 6*time.Second)
		raw, err := s.node.SendAndReceive(ctx, p.String(), nodeInfoProtocol, []byte("{}"))
		ab()
		var ni nodeInfo
		if err == nil && json.Unmarshal(raw, &ni) == nil {
			merken(ni)
			if ni.Validator != "" {
				wo[strings.ToLower(ni.Validator)] = p.String()
			}
		}
	}
}

// wacheErreichbar ergänzt einen Befund „Validator fehlt“, wenn der Node in
// Wahrheit online ist: Dann liegt es nicht am Strom oder Netz (R996).
func wacheErreichbar(b wacheBefund, name string, hoehe uint64, anders, bekannt bool, eigene uint64) wacheBefund {
	switch {
	case bekannt && anders:
		b.Titel = "Eigene Chain: " + name
		b.Text = fmt.Sprintf("%s ist online, baut aber auf einer eigenen Chain (Höhe %d, hier %d). Zahlungen dort gelten im übrigen Netz nicht. Ab R996 schließt er sich von selbst wieder an – aktuelle Fassung aufspielen.", name, hoehe, eigene)
	case bekannt && hoehe+20 < eigene:
		b.Titel = "Validator holt auf: " + name
		b.Text = fmt.Sprintf("%s ist online und lädt fehlende Blöcke nach (Höhe %d von %d). Er baut wieder mit, sobald er fertig ist.", name, hoehe, eigene)
	default:
		b.Titel = "Validator baut nicht: " + name
		b.Text = name + " ist online, baut aber keine Blöcke. Dort die Diagnoseseite prüfen."
	}
	return b
}

// wacheHinweise: laufende Vorfälle für die Diagnoseseite.
func wacheHinweise(h []diagHinweis) []diagHinweis {
	wacheMu.Lock()
	defer wacheMu.Unlock()
	var vorn []diagHinweis
	for _, b := range wacheAktuell {
		if b.Art == "strom" { // steht dort schon
			continue
		}
		stufe := "rot"
		if strings.HasPrefix(b.Art, "fehlt-") {
			stufe = "gelb"
		}
		vorn = append(vorn, diagHinweis{stufe, b.Titel + ". " + b.Text})
	}
	if len(vorn) == 0 {
		return h
	}
	for _, x := range h {
		if x.Stufe != "gruen" {
			vorn = append(vorn, x)
		}
	}
	return vorn
}
