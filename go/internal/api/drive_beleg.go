package api

// Unterschriebene Fahrten und Bewertungen (R1000).
//
// Eine Fahrerbewertung war bis R999 nur vom Node unterschrieben, der sie
// verschickte. Jeder Node konnte damit beliebig viele Bewertungen für oder gegen
// einen Fahrer erfinden.
//
// Jetzt unterschreiben beide Seiten denselben Text über die Fahrt: der Fahrer
// beim Annehmen, der Kunde beim Bezahlen, Abschließen oder Bewerten. Eine
// Bewertung enthält die Unterschrift des Bewertenden UND die Fahrtunterschrift
// des Bewerteten. Sie ist damit für sich allein prüfbar – auch dann noch, wenn
// das Gesuch längst gelöscht ist.
//
// Grenze: Zwei Konten, die sich absprechen, können weiter Fahrten miteinander
// vortäuschen. Verhindert wird, dass jemand OHNE den Bewerteten etwas erfindet.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fundus/node/internal/identity"
	"github.com/fundus/node/internal/storage"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const fahrBelegFrist = 30 * 24 * time.Hour // so lange lässt sich eine Fahrt bewerten

var (
	fahrtIDMuster  = regexp.MustCompile(`^ride:[0-9]{1,30}$`)
	fidMuster      = regexp.MustCompile(`^0x[0-9a-fA-F]{40}$`)
	zahlungsMuster = regexp.MustCompile(`^[0-9a-zA-Z]{0,128}$`)
)

// fahrtFormGueltig: Kennungen einer Fahrt kommen von fremden Nodes und landen in
// der Oberfläche. Nur die erwarteten Formen durchlassen.
func fahrtFormGueltig(r *driveRide) bool {
	return r != nil && fahrtIDMuster.MatchString(r.ID) && fidMuster.MatchString(r.CustomerFID) &&
		(r.DriverFID == "" || fidMuster.MatchString(r.DriverFID)) &&
		(r.TargetDriver == "" || fidMuster.MatchString(r.TargetDriver)) &&
		zahlungsMuster.MatchString(r.EscrowID)
}

func fahrtText(ride, kunde, fahrer string) []byte {
	return []byte("fundus-fahrt-v1|" + strings.ToLower(ride+"|"+kunde+"|"+fahrer))
}

func fahrtSigGueltig(ride, kunde, fahrer, wer, sig, pub string) bool {
	if sig == "" || kunde == "" || fahrer == "" || strings.EqualFold(kunde, fahrer) {
		return false
	}
	t := fahrtText(ride, kunde, fahrer)
	return geprueft.frage(func() bool { return identity.Verify(t, sig, wer, pub) }, "fahrt", string(t), strings.ToLower(wer), sig, pub)
}

// fahrtUnterschreiben: Unterschrift des Angemeldeten über die Fahrt, als Daten
// für die Weitergabe an den Node, dem das Gesuch gehört.
func (s *Server) fahrtUnterschreiben(c *gin.Context, r *driveRide, fahrer string) (sig, pub string) {
	sess := s.getSession(c)
	if sess == nil || sess.identity == nil || r == nil || fahrer == "" {
		return "", ""
	}
	sig, err := sess.identity.Sign(fahrtText(r.ID, r.CustomerFID, fahrer))
	if err != nil {
		return "", ""
	}
	return sig, sess.identity.PublicKeyHex
}

func mitFahrtSig(d map[string]any, sig, pub string) map[string]any {
	if d == nil {
		d = map[string]any{}
	}
	if sig != "" {
		d["sig"], d["pub"] = sig, pub
	}
	return d
}

// bestaetigen trägt eine gültige Unterschrift bei der passenden Seite ein.
func (r *driveRide) bestaetigen(fid, sig, pub string) {
	if !fahrtSigGueltig(r.ID, r.CustomerFID, r.DriverFID, fid, sig, pub) {
		return
	}
	if strings.EqualFold(fid, r.DriverFID) {
		r.DriverSig, r.DriverPub = sig, pub
	} else if strings.EqualFold(fid, r.CustomerFID) {
		r.CustomerSig, r.CustomerPub = sig, pub
	}
}

// ── Beleg: was nach dem Löschen des Gesuchs zum Bewerten übrig bleibt ────────

type fahrBeleg struct {
	RideID       string `json:"ride_id"`
	Customer     string `json:"customer"`
	CustomerName string `json:"customer_name"`
	CustomerSig  string `json:"customer_sig"`
	CustomerPub  string `json:"customer_pub"`
	Driver       string `json:"driver"`
	DriverName   string `json:"driver_name"`
	DriverSig    string `json:"driver_sig"`
	DriverPub    string `json:"driver_pub"`
	DoneAt       int64  `json:"done_at"`
	Bewertet     bool   `json:"bewertet"`
}

func fahrBelegID(ride, fid string) string { return strings.ToLower(ride + "-" + fid) }

func fahrBelegAus(rec *storage.Record) *fahrBeleg {
	if rec == nil || rec.DeletedAt != nil {
		return nil
	}
	raw, _ := json.Marshal(rec.Data)
	var b fahrBeleg
	if json.Unmarshal(raw, &b) != nil || b.RideID == "" {
		return nil
	}
	return &b
}

// belegAblegen hebt die Unterschriften einer abgeschlossenen Fahrt für fid auf
// (nur auf diesem Node). Adressen und Strecke werden bewusst nicht übernommen.
func (s *Server) belegAblegen(r *driveRide, fid string) {
	fid = strings.ToLower(fid)
	if s.store == nil || r == nil || r.Status != "done" || r.DriverFID == "" || !fahrtFormGueltig(r) ||
		(!strings.EqualFold(fid, r.CustomerFID) && !strings.EqualFold(fid, r.DriverFID)) {
		return
	}
	id := fahrBelegID(r.ID, fid)
	alt, _ := s.store.Get(storage.RecordFahrBeleg, id)
	b := fahrBelegAus(alt)
	if b == nil {
		b = &fahrBeleg{RideID: r.ID, Customer: strings.ToLower(r.CustomerFID), Driver: strings.ToLower(r.DriverFID), DoneAt: time.Now().Unix()}
	} else if !strings.EqualFold(b.Driver, r.DriverFID) || !strings.EqualFold(b.Customer, r.CustomerFID) {
		return
	}
	b.CustomerName, b.DriverName = r.CustomerName, r.DriverName
	if fahrtSigGueltig(b.RideID, b.Customer, b.Driver, b.Driver, r.DriverSig, r.DriverPub) {
		b.DriverSig, b.DriverPub = r.DriverSig, r.DriverPub
	}
	if fahrtSigGueltig(b.RideID, b.Customer, b.Driver, b.Customer, r.CustomerSig, r.CustomerPub) {
		b.CustomerSig, b.CustomerPub = r.CustomerSig, r.CustomerPub
	}
	s.belegSpeichern(b, fid)
}

func (s *Server) belegSpeichern(b *fahrBeleg, fid string) {
	jetzt := time.Now()
	if err := s.store.Put(&storage.Record{ID: fahrBelegID(b.RideID, fid), Type: storage.RecordFahrBeleg,
		OwnerID: s.nodeID(), CreatedAt: jetzt, UpdatedAt: jetzt, Data: toMap(b)}); err != nil && s.log != nil {
		s.log.Warn("Fahrtbeleg nicht gespeichert", zap.Error(err))
	}
}

// gegenSig: Fahrtunterschrift der Gegenseite von fid. Hat der Kunde nur bewertet
// und sonst nichts bestätigt, steckt sie in seiner Bewertung.
func (s *Server) gegenSig(b *fahrBeleg, fid string) (gegen, sig, pub string) {
	if strings.EqualFold(fid, b.Customer) {
		return b.Driver, b.DriverSig, b.DriverPub
	}
	if b.CustomerSig == "" {
		if rec, err := s.store.Get(storage.RecordRating, fahrtBewertungID(b.RideID, b.Customer)); err == nil && rec != nil {
			if w, ok := fahrtBewertungLesen(rec.Data); ok && w.Driver == b.Driver {
				return b.Customer, w.FahrtSig, w.AuthorPub
			}
		}
	}
	return b.Customer, b.CustomerSig, b.CustomerPub
}

// GET /bewertbar – abgeschlossene Fahrten, die der Angemeldete noch bewerten kann.
func (s *Server) driveBewertbar(c *gin.Context) {
	me := s.sessionFID(c)
	out := []gin.H{}
	if me != "" {
		recs, _ := s.store.List(storage.RecordFahrBeleg)
		for _, rec := range recs {
			b := fahrBelegAus(rec)
			if b == nil || b.Bewertet || rec.ID != fahrBelegID(b.RideID, me) || time.Since(time.Unix(b.DoneAt, 0)) > fahrBelegFrist {
				continue
			}
			gegen, sig, _ := s.gegenSig(b, me)
			if sig == "" {
				continue
			}
			name, rolle := b.CustomerName, "Kunde"
			if gegen == b.Driver {
				name, rolle = b.DriverName, "Fahrer"
			}
			out = append(out, gin.H{"id": b.RideID, "fid": gegen, "name": name, "rolle": rolle, "done_at": b.DoneAt})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["done_at"].(int64) > out[j]["done_at"].(int64) })
	c.JSON(http.StatusOK, gin.H{"fahrten": out})
}

func (s *Server) belegeAufraeumen() {
	recs, err := s.store.List(storage.RecordFahrBeleg)
	if err != nil {
		return
	}
	for _, rec := range recs {
		if b := fahrBelegAus(rec); b == nil || time.Since(time.Unix(b.DoneAt, 0)) > fahrBelegFrist {
			_ = s.store.HardDelete(storage.RecordFahrBeleg, rec.ID)
		}
	}
}

// ── Bewertung ───────────────────────────────────────────────────────────────

type fahrtBewertung struct {
	Kind      string `json:"kind"` // "drive"
	RideID    string `json:"ride_id"`
	Customer  string `json:"customer"`
	Driver    string `json:"driver"`
	Author    string `json:"author"`
	Subject   string `json:"subject"`
	Stars     int    `json:"stars"`
	Comment   string `json:"comment"`
	TS        int64  `json:"ts"`
	AuthorPub string `json:"author_pub"`
	Sig       string `json:"sig"`       // Bewertender über die Bewertung
	FahrtSig  string `json:"fahrt_sig"` // Bewertender über die Fahrt
	GegenPub  string `json:"gegen_pub"`
	GegenSig  string `json:"gegen_sig"` // Bewerteter über die Fahrt
}

func fahrtBewertungID(ride, author string) string {
	return "rating-drive-" + strings.TrimPrefix(ride, "ride:") + "-" + strings.ToLower(author)
}

func (w *fahrtBewertung) text() []byte {
	return []byte(fmt.Sprintf("fundus-fahrtbewertung-v1|%s|%s|%s|%d|%d|%s", w.RideID, w.Author, w.Subject, w.Stars, w.TS, w.Comment))
}

// fahrtBewertungLesen liest und prüft eine Bewertung vollständig.
func fahrtBewertungLesen(d map[string]any) (*fahrtBewertung, bool) {
	raw, err := json.Marshal(d)
	if err != nil {
		return nil, false
	}
	var w fahrtBewertung
	if json.Unmarshal(raw, &w) != nil || w.Kind != "drive" || w.Stars < 1 || w.Stars > 5 ||
		utf8.RuneCountInString(w.Comment) > 500 || !fahrtIDMuster.MatchString(w.RideID) {
		return nil, false
	}
	for _, f := range []string{w.Customer, w.Driver, w.Author, w.Subject} {
		if !fidMuster.MatchString(f) || f != strings.ToLower(f) {
			return nil, false
		}
	}
	if !(w.Author == w.Customer && w.Subject == w.Driver) && !(w.Author == w.Driver && w.Subject == w.Customer) {
		return nil, false
	}
	t := w.text()
	ok := fahrtSigGueltig(w.RideID, w.Customer, w.Driver, w.Author, w.FahrtSig, w.AuthorPub) &&
		fahrtSigGueltig(w.RideID, w.Customer, w.Driver, w.Subject, w.GegenSig, w.GegenPub) &&
		geprueft.frage(func() bool { return identity.Verify(t, w.Sig, w.Author, w.AuthorPub) }, "fahrtbewertung", string(t), w.Sig, w.AuthorPub)
	return &w, ok
}

// bewertungPruefen lässt nur Bewertungen in den Speicher, die der Bewertende
// selbst unterschrieben hat. Handelsbewertungen werden zusätzlich beim Anzeigen
// gegen die Chain geprüft – beim Eintreffen kann sie hier noch fehlen.
func bewertungPruefen(neu, alt *storage.Record) bool {
	if neu == nil {
		return false
	}
	stand := func(r *storage.Record) (int64, bool) {
		if r == nil || r.DeletedAt != nil || r.Data == nil {
			return 0, false
		}
		if k, _ := r.Data["kind"].(string); k == "drive" {
			w, ok := fahrtBewertungLesen(r.Data)
			if !ok || r.ID != fahrtBewertungID(w.RideID, w.Author) {
				return 0, false
			}
			return w.TS, true
		}
		b, ok := ratingUnterschrift(r.Data)
		return b.Time, ok && r.ID == "rating-"+b.EscrowID+"-"+b.Rater && utf8.RuneCountInString(b.Comment) <= 500
	}
	t, ok := stand(neu)
	if !ok || t > time.Now().Add(10*time.Minute).Unix() {
		return false
	}
	// Eine ältere, echte Fassung darf die neuere nicht wieder verdrängen.
	altT, altOK := stand(alt)
	return !altOK || t >= altT
}

// altbewertungenEntfernen: Fahrerbewertungen von vor R1000 lassen sich nicht
// mehr prüfen und zählen nicht.
func (s *Server) altbewertungenEntfernen() {
	recs, err := s.store.List(storage.RecordRating)
	if err != nil {
		return
	}
	n := 0
	for _, r := range recs {
		if r == nil || r.Data == nil || r.Data["kind"] != "drive" {
			continue
		}
		if _, ok := fahrtBewertungLesen(r.Data); !ok && s.store.HardDelete(storage.RecordRating, r.ID) == nil {
			n++
		}
	}
	if n > 0 && s.log != nil {
		s.log.Info("Fahrerbewertungen ohne Unterschrift entfernt", zap.Int("anzahl", n))
	}
}

// POST /rides/:id/rate {stars, comment}
func (s *Server) driveRateDriver(c *gin.Context) {
	me := s.sessionFID(c)
	sess := s.getSession(c)
	if me == "" || sess == nil || sess.identity == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Bitte zuerst anmelden."})
		return
	}
	var req struct {
		Stars   int    `json:"stars"`
		Comment string `json:"comment"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Stars < 1 || req.Stars > 5 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Bitte 1 bis 5 Sterne angeben."})
		return
	}
	kommentar := strings.TrimSpace(strings.ToValidUTF8(strings.ReplaceAll(req.Comment, "\r", ""), ""))
	if utf8.RuneCountInString(kommentar) > 500 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Kommentar höchstens 500 Zeichen."})
		return
	}
	id := c.Param("id")
	// Steht das Gesuch noch da, den Beleg daraus anlegen bzw. ergänzen.
	if _, r, err := s.driveLoadRide(id); err == nil {
		if !strings.EqualFold(r.CustomerFID, me) && !strings.EqualFold(r.DriverFID, me) {
			c.JSON(http.StatusForbidden, gin.H{"error": "Nur die Beteiligten dieser Fahrt können bewerten."})
			return
		}
		if r.Status != "done" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Erst nach Abschluss der Fahrt bewertbar."})
			return
		}
		s.belegAblegen(r, me)
	}
	rec, _ := s.store.Get(storage.RecordFahrBeleg, fahrBelegID(id, me))
	b := fahrBelegAus(rec)
	if b == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Diese Fahrt lässt sich nicht mehr bewerten (bis 30 Tage nach Abschluss möglich)."})
		return
	}
	gegen, gsig, gpub := s.gegenSig(b, me)
	if gsig == "" {
		grund := "Der Kunde hat die Fahrt noch nicht bestätigt. Bewerten geht, sobald er bezahlt, abschließt oder selbst bewertet."
		if gegen == b.Driver {
			grund = "Der Fahrer hat diese Fahrt nicht unterschrieben. Sein Node ist wahrscheinlich älter als R1000 – ohne Unterschrift würde die Bewertung nirgends zählen."
		}
		c.JSON(http.StatusConflict, gin.H{"error": grund})
		return
	}
	w := &fahrtBewertung{Kind: "drive", RideID: b.RideID, Customer: b.Customer, Driver: b.Driver, Author: me, Subject: gegen,
		Stars: req.Stars, Comment: kommentar, TS: time.Now().Unix(), AuthorPub: sess.identity.PublicKeyHex, GegenPub: gpub, GegenSig: gsig}
	var err error
	if w.Sig, err = sess.identity.Sign(w.text()); err == nil {
		w.FahrtSig, err = sess.identity.Sign(fahrtText(b.RideID, b.Customer, b.Driver))
	}
	if err != nil {
		s.internalError(c, err)
		return
	}
	out := &storage.Record{ID: fahrtBewertungID(w.RideID, me), Type: storage.RecordRating,
		OwnerID: s.nodeID(), CreatedAt: time.Now(), UpdatedAt: time.Now(), Data: toMap(w)}
	if s.node != nil {
		if sig, err := s.node.SignData(out.ZumUnterschreiben()); err == nil {
			out.Signature = sig
		}
	}
	if err := s.store.Put(out); err != nil {
		s.internalError(c, err)
		return
	}
	s.drivePublish(out)
	b.Bewertet = true
	s.belegSpeichern(b, me)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
