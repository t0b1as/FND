package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fundus/node/internal/config"
	"github.com/fundus/node/internal/identity"
	"github.com/fundus/node/internal/storage"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func r1000Konto(t *testing.T, name string) *identity.Identity {
	t.Helper()
	id, err := identity.Derive(name+"@test.de", "ein-langes-passwort-1000")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func r1000Satz(t *testing.T, ride string, kunde, fahrer, autor *identity.Identity, sterne int, ts int64) *storage.Record {
	t.Helper()
	l := func(i *identity.Identity) string { return strings.ToLower(i.FundusID) }
	gegen := fahrer
	if autor == fahrer {
		gegen = kunde
	}
	w := &fahrtBewertung{Kind: "drive", RideID: ride, Customer: l(kunde), Driver: l(fahrer), Author: l(autor), Subject: l(gegen),
		Stars: sterne, TS: ts, AuthorPub: autor.PublicKeyHex, GegenPub: gegen.PublicKeyHex}
	w.Sig, _ = autor.Sign(w.text())
	w.FahrtSig, _ = autor.Sign(fahrtText(ride, l(kunde), l(fahrer)))
	w.GegenSig, _ = gegen.Sign(fahrtText(ride, l(kunde), l(fahrer)))
	return &storage.Record{ID: fahrtBewertungID(ride, l(autor)), Type: storage.RecordRating, UpdatedAt: time.Now(), Data: toMap(w)}
}

func TestBewertungFaelschungR1000(t *testing.T) {
	st, err := storage.New(t.TempDir(), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.SetValidator(storage.RecordRating, bewertungPruefen)
	k, f, x := r1000Konto(t, "k"), r1000Konto(t, "f"), r1000Konto(t, "x")
	s := &Server{store: st, log: zap.NewNop()}
	jetzt := time.Now().Unix()
	gut := func() *storage.Record { return r1000Satz(t, "ride:7", k, f, k, 5, jetzt) }

	// Der Fahrer hat nie zugesagt: x unterschreibt an seiner Stelle.
	erfunden := r1000Satz(t, "ride:8", k, f, k, 1, jetzt)
	sig, _ := x.Sign(fahrtText("ride:8", k.FundusID, f.FundusID))
	erfunden.Data["gegen_sig"], erfunden.Data["gegen_pub"] = sig, x.PublicKeyHex
	mach := func(aendern func(*storage.Record)) *storage.Record { r := gut(); aendern(r); return r }
	for name, r := range map[string]*storage.Record{
		"ohne Zusage des Fahrers":  erfunden,
		"Sterne geändert":          mach(func(r *storage.Record) { r.Data["stars"] = 1 }),
		"Kommentar geändert":       mach(func(r *storage.Record) { r.Data["comment"] = "schlecht" }),
		"andere Fahrt":             mach(func(r *storage.Record) { r.Data["ride_id"] = "ride:9"; r.ID = fahrtBewertungID("ride:9", k.FundusID) }),
		"unter zweiter Kennung":    mach(func(r *storage.Record) { r.ID += "x" }),
		"von vor R1000":            {ID: "rating-drive-1-" + k.FundusID, Type: storage.RecordRating, Data: map[string]any{"kind": "drive", "subject": f.FundusID, "stars": 5}},
		"aus der Zukunft":          r1000Satz(t, "ride:7", k, f, k, 5, jetzt+3600),
		"sich selbst":              r1000Satz(t, "ride:7", k, k, k, 5, jetzt),
		"Handel ohne Unterschrift": {ID: "rating-ab-0x1", Type: storage.RecordRating, Data: map[string]any{"escrow_id": "ab", "rater": "0x1", "ratee": "0x2", "stars": 5, "time": 1}},
	} {
		r.UpdatedAt = time.Now()
		_ = st.PutSynced(r)
		if d, _ := st.Get(storage.RecordRating, r.ID); d != nil {
			t.Error("angenommen: ", name)
		}
	}
	if err := st.PutSynced(gut()); err != nil {
		t.Fatal(err)
	}
	if r := s.driverRating(f.FundusID); r["count"] != 1 || r["avg"] != 5.0 {
		t.Fatal(r)
	}
	// Fahrer über Kunde: gültig, zählt aber nicht als Fahrerbewertung des Kunden.
	if err := st.Put(r1000Satz(t, "ride:7", k, f, f, 1, jetzt)); err != nil {
		t.Fatal(err)
	}
	if r := s.driverRating(k.FundusID); r["count"] != 0 {
		t.Fatal(r)
	}
	// Eine alte echte Fassung verdrängt die neue nicht.
	alt := r1000Satz(t, "ride:7", k, f, k, 1, jetzt-100)
	alt.UpdatedAt = time.Now().Add(time.Minute)
	_ = st.PutSynced(alt)
	if r := s.driverRating(f.FundusID); r["avg"] != 5.0 {
		t.Fatal("alte Fassung wieder eingespielt", r)
	}
}

func TestFremdeKennungenR1000(t *testing.T) {
	kd := "0x" + strings.Repeat("a", 40)
	for _, d := range []map[string]any{
		{"id": "ride:1');alert(1)//", "customer_fid": kd},
		{"id": "ride:1", "customer_fid": kd, "driver_fid": "<img src=x>"},
		{"id": "ride:1", "customer_fid": kd, "escrow_id": "a'b"},
		{"id": "ride:1"},
	} {
		if rideFromRecord(&storage.Record{ID: d["id"].(string), Data: d}) != nil {
			t.Error("angenommen: ", d)
		}
	}
	if rideFromRecord(&storage.Record{ID: "ride:1", Data: map[string]any{"id": "ride:1", "customer_fid": kd}}) == nil {
		t.Error("gültiges Gesuch abgelehnt")
	}
	if driverFromRecord(&storage.Record{ID: "driver:x", Data: map[string]any{"fid": kd}}) != nil {
		t.Error("Profil unter fremder Kennung")
	}
}

// Ganzer Ablauf über die Schnittstelle: annehmen, abschließen, Gesuch gelöscht, bewerten.
func TestFahrtAblaufR1000(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, err := storage.New(t.TempDir(), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.SetValidator(storage.RecordRating, bewertungPruefen)
	s := &Server{store: st, log: zap.NewNop(), cfg: &config.Config{}, router: gin.New()}
	s.registerDriveRoutes()
	k, f, x := r1000Konto(t, "k"), r1000Konto(t, "f"), r1000Konto(t, "x")
	for _, i := range []*identity.Identity{k, f, x} {
		r1000Anmelden(t, s, i)
	}
	ruf := func(wer *identity.Identity, art, pfad, koerper string) (int, map[string]any) {
		r := httptest.NewRequest(art, "/api/v1/drive"+pfad, strings.NewReader(koerper))
		r.Header.Set("Content-Type", "application/json")
		r1000Ausweis(r, wer)
		w := httptest.NewRecorder()
		s.router.ServeHTTP(w, r)
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m
	}
	neu := func(id string) {
		r := driveRide{ID: id, CustomerFID: strings.ToLower(k.FundusID), CustomerName: "Kunde", Status: "open", Stops: []DriveStop{{Label: "A", Lat: 50, Lon: 9}, {Label: "B", Lat: 50.1, Lon: 9}}, CreatedAt: time.Now()}
		if err := st.Put(&storage.Record{ID: id, Type: storage.RecordRide, UpdatedAt: time.Now(), Data: toMap(r)}); err != nil {
			t.Fatal(err)
		}
	}
	muss := func(soll int, wer *identity.Identity, pfad, koerper string) map[string]any {
		t.Helper()
		c, m := ruf(wer, http.MethodPost, pfad, koerper)
		if c != soll {
			t.Fatal(pfad, c, m)
		}
		return m
	}
	offen := func(wer *identity.Identity) int {
		_, m := ruf(wer, http.MethodGet, "/bewertbar", "")
		return len(m["fahrten"].([]any))
	}
	neu("ride:100")
	muss(200, f, "/rides/ride:100/accept", "")
	muss(400, k, "/rides/ride:100/rate", `{"stars":5}`) // noch nicht gefahren
	muss(200, f, "/rides/ride:100/cash", `{"amount_fnd":3}`)
	_ = st.HardDelete(storage.RecordRide, "ride:100") // stündliches Aufräumen
	if offen(k) != 1 || offen(f) != 0 || offen(x) != 0 {
		t.Fatal("bewertbar: ", offen(k), offen(f), offen(x))
	}
	muss(409, f, "/rides/ride:100/rate", `{"stars":5}`) // Kunde hat noch nichts bestätigt
	muss(404, x, "/rides/ride:100/rate", `{"stars":1}`)
	muss(200, k, "/rides/ride:100/rate", `{"stars":4,"comment":"gut"}`)
	if r := s.driverRating(f.FundusID); r["count"] != 1 || r["avg"] != 4.0 {
		t.Fatal(r)
	}
	if offen(k) != 0 || offen(f) != 1 {
		t.Fatal("nach Bewertung: ", offen(k), offen(f))
	}
	muss(200, f, "/rides/ride:100/rate", `{"stars":5}`)

	// Zurückgegeben: die Zusage gilt nicht weiter, ein anderer Fahrer übernimmt.
	neu("ride:101")
	muss(200, f, "/rides/ride:101/accept", "")
	muss(200, f, "/rides/ride:101/release", "")
	if _, r, _ := s.driveLoadRide("ride:101"); r.DriverSig != "" {
		t.Fatal("Unterschrift nach Rückgabe noch da")
	}
	muss(200, x, "/rides/ride:101/accept", "")
	muss(200, k, "/rides/ride:101/done", "")
	if offen(x) != 1 || offen(f) != 0 {
		t.Fatal(offen(x), offen(f))
	}

	// Annahme über einen anderen Node: gleiche Regeln.
	r := &driveRide{ID: "ride:102", CustomerFID: k.FundusID, Status: "open"}
	sig, _ := f.Sign(fahrtText(r.ID, k.FundusID, f.FundusID))
	if err := s.driveApplyAction(r, strings.ToLower(f.FundusID), "accept", map[string]any{"sig": sig, "pub": f.PublicKeyHex}); err != nil || r.DriverSig == "" {
		t.Fatal(err)
	}
	r2 := &driveRide{ID: "ride:103", CustomerFID: k.FundusID, Status: "open"}
	if err := s.driveApplyAction(r2, strings.ToLower(f.FundusID), "accept", map[string]any{"sig": sig, "pub": f.PublicKeyHex}); err != nil || r2.DriverSig != "" {
		t.Fatal("Unterschrift einer anderen Fahrt übernommen", err)
	}
}

func r1000Anmelden(t *testing.T, s *Server, id *identity.Identity) {
	sessionMu.Lock()
	sessionStore[id.FundusID] = &Session{identity: id}
	sessionTokens["t-"+id.FundusID] = id.FundusID
	sessionMu.Unlock()
	t.Cleanup(func() {
		sessionMu.Lock()
		delete(sessionStore, id.FundusID)
		delete(sessionTokens, "t-"+id.FundusID)
		sessionMu.Unlock()
	})
}

func r1000Ausweis(r *http.Request, id *identity.Identity) {
	r.AddCookie(&http.Cookie{Name: "fundus_session", Value: "t-" + id.FundusID})
}
