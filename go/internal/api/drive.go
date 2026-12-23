package api

// Drive – Transportdienst im Fundus-Netz (R635).
//
// Jeder kann BEIDES sein: Fahrer und Kunde. Ein Fahrer hinterlegt sein Profil
// mit Preisen, ein Kunde stellt ein Fahrtgesuch ein – entweder öffentlich für
// alle Fahrer oder gezielt an einen, den er auf der Karte ausgewählt hat.
// Nimmt ein Fahrer ein Gesuch an, wird es gesperrt und verschwindet aus der
// offenen Liste.
//
// Preismodell (vom Fahrer selbst festgelegt):
//   Anfahrtspauschale + Anfahrt-km × Satz + Fahrtstrecke × Satz
// Beide Anfahrtsanteile sind freiwillig; wer nur einen km-Satz nimmt, lässt die
// Pauschale auf 0.
//
// Strecke: über einen Routendienst (OSRM), mit Rückfall auf Luftlinie × 1,25.
// Welcher Weg genutzt wurde, steht in der Antwort – ein geschätzter Preis darf
// den Kunden nicht überraschen.

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"sync"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/fundus/node/internal/geo"
	"github.com/fundus/node/internal/grid"
	"github.com/fundus/node/internal/storage"
	"go.uber.org/zap"
)

// ── Datenmodell ─────────────────────────────────────────────────────────────

// DriveStop ist ein Halt: Start, Zwischenhalt oder Ziel.
type DriveStop struct {
	Label string  `json:"label"`          // Adresse/Beschreibung, wie der Kunde sie eingab
	Lat   float64 `json:"lat"`
	Lon   float64 `json:"lon"`
}

// DriveGoods beschreibt Ware statt Personen.
type DriveGoods struct {
	LengthCm float64 `json:"length_cm"`
	WidthCm  float64 `json:"width_cm"`
	HeightCm float64 `json:"height_cm"`
	WeightKg float64 `json:"weight_kg"`
	Desc     string  `json:"desc"`
}

// driveDriver ist das Fahrerprofil (abgelegt als RecordDriver, ID "driver:<fid>").
type driveDriver struct {
	FID             string      `json:"fid"`
	Name            string      `json:"name"`
	Active          bool        `json:"active"`            // nimmt derzeit Aufträge an
	PerKmFND        float64     `json:"per_km_fnd"`        // Fahrtkosten je km
	ApproachFlatFND float64     `json:"approach_flat_fnd"` // An-/Abfahrtspauschale
	ApproachPerKm   float64     `json:"approach_per_km"`   // An-/Abfahrt je km
	Lat             float64     `json:"lat"`               // Standort (Startpunkt des Fahrers)
	Lon             float64     `json:"lon"`
	PLZ             string      `json:"plz"`
	RadiusKm        float64     `json:"radius_km"`         // Einsatzgebiet
	Vehicle         string      `json:"vehicle"`
	Goods           bool        `json:"goods"`             // transportiert auch Ware
	Cargo           DriveGoods  `json:"cargo"`             // maximale Maße/Gewicht
	Seats           int         `json:"seats"`
	Note            string      `json:"note"`
	UpdatedAt       time.Time   `json:"updated_at"`
}

// driveRide ist ein Fahrtgesuch (RecordRide, ID "ride:<zeit><zufall>").
type driveRide struct {
	ID           string      `json:"id"`
	CustomerFID  string      `json:"customer_fid"`
	CustomerName string      `json:"customer_name"`
	Kind         string      `json:"kind"`          // "person" | "goods"
	Stops        []DriveStop `json:"stops"`         // mindestens Start und Ziel
	DistanceKm   float64     `json:"distance_km"`
	DurationMin  float64     `json:"duration_min"`
	RouteSource  string      `json:"route_source"`  // "osrm" | "luftlinie"
	Geometry     string      `json:"geometry,omitempty"` // Streckenverlauf für die Karte (R641)
	Goods        DriveGoods  `json:"goods,omitempty"`
	Seats        int         `json:"seats,omitempty"`
	WhenText     string      `json:"when_text"`     // Wunschzeit als Freitext
	Note         string      `json:"note"`
	TargetDriver string      `json:"target_driver"` // leer = öffentlich für alle
	Status       string      `json:"status"`        // "open" | "locked" | "done" | "cancelled"
	DriverFID    string      `json:"driver_fid"`
	DriverName   string      `json:"driver_name,omitempty"` // Anzeigename des Fahrers (R637)
	// Ankunft und Livestandort (R643)
	EtaMin       float64     `json:"eta_min,omitempty"`      // Minuten bis zum ersten Halt
	EtaAt        *time.Time  `json:"eta_at,omitempty"`       // voraussichtliche Ankunft
	DriverLat    float64     `json:"driver_lat,omitempty"`   // zuletzt gemeldeter Standort
	DriverLon    float64     `json:"driver_lon,omitempty"`
	DriverSeenAt *time.Time  `json:"driver_seen_at,omitempty"`
	PriceFND     float64     `json:"price_fnd"`     // vereinbarter Preis beim Annehmen
	// Schätzung beim Einstellen (R639): Damit am Gesuch ein Preis steht, auch
	// bevor ein Fahrer zugesagt hat. Grundlage ist der nächstgelegene Fahrer.
	EstimateFND   float64 `json:"estimate_fnd,omitempty"`
	EstimateName  string  `json:"estimate_name,omitempty"`
	EstimateCount int     `json:"estimate_count,omitempty"`
	// Bezahlung (R636)
	PaymentMode  string      `json:"payment_mode,omitempty"` // "escrow" | "cash"
	EscrowID     string      `json:"escrow_id,omitempty"`
	PaidFND      float64     `json:"paid_fnd,omitempty"`
	PaidAt       *time.Time  `json:"paid_at,omitempty"`
	CreatedAt    time.Time   `json:"created_at"`
	LockedAt     *time.Time  `json:"locked_at,omitempty"`
	DoneAt       *time.Time  `json:"done_at,omitempty"`
}

// ── Preisberechnung ─────────────────────────────────────────────────────────

// drivePrice rechnet den Fahrpreis aus. anfahrtKm ist die Strecke vom Standort
// des Fahrers zum ersten Halt; sie zählt doppelt, wenn der Fahrer auch die
// Abfahrt berechnet – deshalb der Faktor im Aufruf.
func drivePrice(d *driveDriver, strecke, anfahrtKm float64) (gesamt, fahrt, anfahrt float64) {
	fahrt = strecke * d.PerKmFND
	anfahrt = d.ApproachFlatFND + anfahrtKm*d.ApproachPerKm
	gesamt = fahrt + anfahrt
	return rund2(gesamt), rund2(fahrt), rund2(anfahrt)
}

func rund2(v float64) float64 { return math.Round(v*100) / 100 }

// ── Routenberechnung ────────────────────────────────────────────────────────

type driveRoute struct {
	DistanceKm  float64 `json:"distance_km"`
	DurationMin float64 `json:"duration_min"`
	// Reine Fahrzeit des Routendienstes, ohne unsere Aufschläge (R641).
	// Hilfreich auf der Vorschau: Der Kunde sieht, worauf die Schätzung fußt.
	DurationRawMin float64 `json:"duration_raw_min,omitempty"`
	Source         string  `json:"source"`
	Geometry       string  `json:"geometry,omitempty"` // Polyline für die Karte
}

// luftlinienRoute: Rückfall ohne Routendienst. Der Faktor 1,25 bildet ab, dass
// Straßen nicht gerade verlaufen – eine Schätzung, klar als solche gekennzeichnet.
func luftlinienRoute(stops []DriveStop) driveRoute {
	var km float64
	for i := 1; i < len(stops); i++ {
		km += geo.HaversineKm(stops[i-1].Lat, stops[i-1].Lon, stops[i].Lat, stops[i].Lon)
	}
	km *= 1.25
	return driveRoute{
		DistanceKm:  rund2(km),
		DurationMin: fahrzeitMin(km, len(stops)),
		Source:      "luftlinie",
	}
}

// fahrzeitMin schätzt die Fahrzeit realistisch (R639).
//
// Vorher wurde pauschal mit 50 km/h gerechnet. Das ist weit daneben, vor allem
// auf kurzen Strecken: 5 km durch den Ort dauern keine 6 Minuten, sondern eher
// eine Viertelstunde. Jetzt hängt die Durchschnittsgeschwindigkeit von der
// Entfernung ab – kurze Fahrten laufen über Ortsstraßen mit Ampeln, lange zum
// guten Teil über Landstraße und Autobahn. Dazu eine Grundzeit fürs Losfahren
// und Parken sowie ein Zuschlag je Zwischenhalt.
func fahrzeitMin(km float64, halte int) float64 {
	// R640: Nochmals nach unten korrigiert. Die ursprüngliche Annahme von
	// 50 km/h war in der Praxis rund doppelt so schnell wie die Wirklichkeit.
	// Diese Werte treffen eine Fahrt über Land mit Ortsdurchfahrten: 42 km
	// dauern damit etwa 100 Minuten statt der früheren 50.
	var v float64 // mittlere Geschwindigkeit in km/h
	switch {
	case km < 10:
		v = 22
	case km < 50:
		v = 26
	default:
		v = 45 // auf langen Strecken fällt Autobahnanteil ins Gewicht
	}
	min := km/v*60 + 5 // 5 Minuten fürs Losfahren und Parken
	if halte > 2 {
		min += float64(halte-2) * 5 // je Zwischenhalt fünf Minuten
	}
	return math.Round(min)
}

// osrmRoute fragt einen Routendienst. Fehler sind kein Drama – dann greift die
// Schätzung. Die Adresse ist einstellbar, damit ein eigener Dienst genutzt
// werden kann (FUNDUS_DRIVE_OSRM).
func (s *Server) osrmRoute(ctx context.Context, stops []DriveStop) (driveRoute, error) {
	basis := strings.TrimRight(s.driveOSRMBase(), "/")
	if basis == "" {
		return driveRoute{}, fmt.Errorf("kein Routendienst eingestellt")
	}
	teile := make([]string, 0, len(stops))
	for _, st := range stops {
		teile = append(teile, fmt.Sprintf("%.6f,%.6f", st.Lon, st.Lat)) // OSRM: lon,lat
	}
	url := basis + "/route/v1/driving/" + strings.Join(teile, ";") +
		"?overview=simplified&geometries=polyline&alternatives=false&steps=false"

	rctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, url, nil)
	if err != nil {
		return driveRoute{}, err
	}
	req.Header.Set("User-Agent", "FundusNode/Drive")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return driveRoute{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return driveRoute{}, fmt.Errorf("Routendienst antwortete mit %d", resp.StatusCode)
	}
	var out struct {
		Code   string `json:"code"`
		Routes []struct {
			Distance float64 `json:"distance"` // Meter
			Duration float64 `json:"duration"` // Sekunden
			Geometry string  `json:"geometry"`
		} `json:"routes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return driveRoute{}, err
	}
	if out.Code != "Ok" || len(out.Routes) == 0 {
		return driveRoute{}, fmt.Errorf("keine Route gefunden")
	}
	r := out.Routes[0]
	// Der Routendienst rechnet mit freier Fahrt: keine Ampeln, kein Verkehr,
	// kein Halten. In der Praxis dauert es deutlich länger (R640). Zusätzlich
	// nehmen wir den größeren der beiden Werte – die eigene Schätzung und die
	// aufgeschlagene Dienstzeit –, damit nie zu optimistisch gerechnet wird.
	kmGefahren := r.Distance / 1000
	dauer := r.Duration/60*1.5 + 5
	if len(stops) > 2 {
		dauer += float64(len(stops)-2) * 5 // je Zwischenhalt
	}
	if eigene := fahrzeitMin(kmGefahren, len(stops)); eigene > dauer {
		dauer = eigene
	}
	return driveRoute{
		DistanceKm:     rund2(r.Distance / 1000),
		DurationMin:    math.Round(dauer),
		DurationRawMin: math.Round(r.Duration / 60),
		Source:         "osrm",
		Geometry:       r.Geometry,
	}, nil
}

// routeFor liefert die Route, mit Rückfall auf die Schätzung.
func (s *Server) routeFor(ctx context.Context, stops []DriveStop) driveRoute {
	if len(stops) < 2 {
		return driveRoute{Source: "luftlinie"}
	}
	if r, err := s.osrmRoute(ctx, stops); err == nil && r.DistanceKm > 0 {
		return r
	} else if err != nil && s.log != nil {
		s.log.Debug("Routendienst nicht erreichbar – Luftlinie wird geschätzt", zap.Error(err))
	}
	return luftlinienRoute(stops)
}

func (s *Server) driveOSRMBase() string {
	if s.cfg != nil && s.cfg.DriveOSRMURL != "" {
		return s.cfg.DriveOSRMURL
	}
	return "https://router.project-osrm.org"
}

// ── Hilfsfunktionen ─────────────────────────────────────────────────────────

func driverFromRecord(rec *storage.Record) *driveDriver {
	if rec == nil || rec.Data == nil {
		return nil
	}
	raw, err := json.Marshal(rec.Data)
	if err != nil {
		return nil
	}
	var d driveDriver
	if json.Unmarshal(raw, &d) != nil {
		return nil
	}
	return &d
}

func rideFromRecord(rec *storage.Record) *driveRide {
	if rec == nil || rec.Data == nil {
		return nil
	}
	raw, err := json.Marshal(rec.Data)
	if err != nil {
		return nil
	}
	var r driveRide
	if json.Unmarshal(raw, &r) != nil {
		return nil
	}
	if r.ID == "" {
		r.ID = rec.ID
	}
	return &r
}

func toMap(v any) map[string]any {
	raw, _ := json.Marshal(v)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return m
}

// ── Endpunkte ───────────────────────────────────────────────────────────────

func (s *Server) registerDriveRoutes() {
	g := s.router.Group("/api/v1/drive")
	{
		g.GET("/drivers", s.driveListDrivers)
		g.GET("/driver/me", s.driveGetOwnProfile)
		g.PUT("/driver/me", s.driveSaveOwnProfile)
		g.POST("/route", s.driveRoute)
		g.GET("/rides", s.driveListRides)
		g.POST("/rides", s.driveCreateRide)
		g.POST("/rides/:id/accept", s.driveAcceptRide)
		g.POST("/rides/:id/release", s.driveReleaseRide)
		g.POST("/rides/:id/done", s.driveDoneRide)
		g.POST("/rides/:id/cancel", s.driveCancelRide)
		g.POST("/rides/:id/rate",   s.driveRateDriver)
		g.POST("/rides/:id/escrow", s.driveLinkEscrow)
		g.POST("/rides/:id/cash",   s.driveCashPaid)
		g.POST("/rides/:id/paid",   s.driveDirectPaid)
		g.POST("/rides/:id/position", s.drivePosition)
		g.GET("/rides/:id/payee",   s.driveDriverWallet)
	}
	// Postleitzahl → Koordinaten (offline, aus der Tabelle des Energie-Netzes).
	// Der Browser braucht das zum Umrechnen der eingegebenen Halte.
	s.router.GET("/api/v1/grid/plz/:plz", func(c *gin.Context) {
		lat, lon := plzCentroid(c.Param("plz"))
		if lat == 0 && lon == 0 {
			c.JSON(http.StatusNotFound, gin.H{"error": "Postleitzahl unbekannt"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"lat": lat, "lon": lon})
	})
}

// GET /drivers?lat=&lon=&radius= – Fahrer für die Karte.
func (s *Server) driveListDrivers(c *gin.Context) {
	recs, err := s.aktiveFahrer()
	if err != nil {
		s.internalError(c, err)
		return
	}
	lat := parseQueryFloat(c, "lat")
	lon := parseQueryFloat(c, "lon")
	radius := parseQueryFloat(c, "radius")

	out := make([]gin.H, 0, len(recs))
	for _, d := range recs {
		if d.FID == "" {
			continue
		}
		eintrag := toMap(d)
		if lat != 0 || lon != 0 {
			dist := geo.HaversineKm(lat, lon, d.Lat, d.Lon)
			if radius > 0 && dist > radius {
				continue
			}
			eintrag["distance_km"] = rund2(dist)
		}
		eintrag["rating"] = s.driverRating(d.FID)
		out = append(out, eintrag)
	}
	sort.Slice(out, func(i, j int) bool {
		di, _ := out[i]["distance_km"].(float64)
		dj, _ := out[j]["distance_km"].(float64)
		return di < dj
	})
	c.JSON(http.StatusOK, gin.H{"drivers": out})
}

// driverRating fasst die Bewertungen eines Fahrers zusammen.
//
// R995: einmal für alle Fahrer gerechnet. Vorher las die Fahrerkarte für JEDEN
// Fahrer den ganzen Bewertungsbestand neu ein.
func (s *Server) driverRating(fid string) gin.H {
	type stand struct {
		summe  float64
		anzahl int
	}
	v, err := s.store.Abgeleitet(storage.RecordRating, "fahrer", func(recs []*storage.Record) any {
		m := map[string]stand{}
		for _, r := range recs {
			if r == nil || r.DeletedAt != nil || r.Data == nil {
				continue
			}
			sub, _ := r.Data["subject"].(string)
			if st, ok := toFloatOK(r.Data["stars"]); ok && sub != "" && st >= 1 && st <= 5 {
				x := m[strings.ToLower(sub)]
				x.summe += st
				x.anzahl++
				m[strings.ToLower(sub)] = x
			}
		}
		return m
	})
	if err != nil {
		return gin.H{"count": 0}
	}
	x := v.(map[string]stand)[strings.ToLower(fid)]
	if x.anzahl == 0 {
		return gin.H{"count": 0}
	}
	return gin.H{"count": x.anzahl, "avg": math.Round(x.summe/float64(x.anzahl)*10) / 10}
}

// aktiveFahrer: alle Fahrer, die gerade Aufträge annehmen. Gemeinsam genutzt:
// nur lesen (R995).
func (s *Server) aktiveFahrer() ([]*driveDriver, error) {
	v, err := s.store.Abgeleitet(storage.RecordDriver, "aktiv", func(recs []*storage.Record) any {
		var l []*driveDriver
		for _, rec := range recs {
			if rec == nil || rec.DeletedAt != nil {
				continue
			}
			if d := driverFromRecord(rec); d != nil && d.Active {
				l = append(l, d)
			}
		}
		return l
	})
	l, _ := v.([]*driveDriver)
	return l, err
}

func (s *Server) driveGetOwnProfile(c *gin.Context) {
	fid := s.sessionFID(c)
	if fid == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Bitte zuerst anmelden."})
		return
	}
	rec, err := s.store.Get(storage.RecordDriver, "driver:"+fid)
	if err != nil || rec == nil {
		c.JSON(http.StatusOK, gin.H{"driver": nil})
		return
	}
	c.JSON(http.StatusOK, gin.H{"driver": driverFromRecord(rec)})
}

func (s *Server) driveSaveOwnProfile(c *gin.Context) {
	fid := s.sessionFID(c)
	if fid == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Bitte zuerst anmelden."})
		return
	}
	var d driveDriver
	if err := c.ShouldBindJSON(&d); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	d.FID = fid // nicht aus dem Körper übernehmbar
	// Name immer aus dem Verzeichnis (R637): Der Browser schickte ihn leer, und
	// in der Fahrerliste stand dann nur die gekürzte Kennung.
	d.Name = s.displayNameFor(fid)
	d.UpdatedAt = time.Now()
	if d.PerKmFND < 0 || d.ApproachFlatFND < 0 || d.ApproachPerKm < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Preise dürfen nicht negativ sein."})
		return
	}
	// Standort: wenn nicht gesetzt, aus der Postleitzahl ableiten.
	if d.Lat == 0 && d.Lon == 0 && d.PLZ != "" {
		d.Lat, d.Lon = plzCentroid(d.PLZ)
	}
	// Gehört das Profil einem anderen Node? Dann dorthin weiterreichen (R645) –
	// sonst trüge die Fassung die falsche Unterschrift und bliebe unsichtbar.
	if vorhanden, verr := s.store.Get(storage.RecordDriver, "driver:"+fid); verr == nil &&
		vorhanden != nil && !s.driveIsOwner(vorhanden) {
		if s.driveForward(c, vorhanden, "profile", toMap(d)) {
			return
		}
	}
	rec := &storage.Record{
		ID:        "driver:" + fid,
		Type:      storage.RecordDriver,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
		Data:      toMap(d),
	}
	if s.node != nil {
		rec.OwnerID = s.node.ID().String()
		if sig, err := s.node.SignData(rec.ZumUnterschreiben()); err == nil {
			rec.Signature = sig
		}
	}
	if err := s.store.Put(rec); err != nil {
		s.internalError(c, err)
		return
	}
	s.drivePublish(rec)
	c.JSON(http.StatusOK, gin.H{"ok": true, "driver": d})
}

// POST /route – Strecke für eine Liste von Halten.
func (s *Server) driveRoute(c *gin.Context) {
	var req struct {
		Stops []DriveStop `json:"stops"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Stops) < 2 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Mindestens Start und Ziel angeben."})
		return
	}
	if len(req.Stops) > 12 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Höchstens 12 Halte."})
		return
	}
	r := s.routeFor(c.Request.Context(), req.Stops)
	c.JSON(http.StatusOK, r)
}

// GET /rides – offene Gesuche plus die eigenen (als Kunde oder Fahrer).
func (s *Server) driveListRides(c *gin.Context) {
	recs, err := s.store.List(storage.RecordRide)
	if err != nil {
		s.internalError(c, err)
		return
	}
	me := s.sessionFID(c)
	out := make([]gin.H, 0, len(recs))
	for _, rec := range recs {
		if rec == nil || rec.DeletedAt != nil {
			continue
		}
		r := rideFromRecord(rec)
		if r == nil {
			continue
		}
		// Sichtbar: alle offenen Gesuche (jeder kann Fahrer sein) sowie alles,
		// woran man selbst beteiligt ist.
		beteiligt := me != "" && (strings.EqualFold(r.CustomerFID, me) || strings.EqualFold(r.DriverFID, me) ||
			strings.EqualFold(r.TargetDriver, me))
		if r.Status != "open" && !beteiligt {
			continue
		}
		// Gezielte Anfragen sieht nur der angefragte Fahrer (und der Kunde).
		if r.TargetDriver != "" && !beteiligt {
			continue
		}
		// Schätzung für offene Gesuche NEU rechnen (R640): Sie wurde beim
		// Einstellen festgeschrieben – ein Fahrer, der sein Profil erst danach
		// anlegt, tauchte dort nie auf. Jetzt gilt immer der aktuelle Stand.
		if r.Status == "open" && len(r.Stops) > 0 {
			r.EstimateFND, r.EstimateName, r.EstimateCount = s.schaetzePreis(r.Stops[0], r.DistanceKm)
		}
		eintrag := toMap(r)
		eintrag["mine"] = me != "" && strings.EqualFold(r.CustomerFID, me)
		eintrag["driving"] = me != "" && strings.EqualFold(r.DriverFID, me)
		out = append(out, eintrag)
	}
	sort.Slice(out, func(i, j int) bool {
		return fmt.Sprint(out[i]["created_at"]) > fmt.Sprint(out[j]["created_at"])
	})
	c.JSON(http.StatusOK, gin.H{"rides": out})
}

func (s *Server) driveCreateRide(c *gin.Context) {
	fid := s.sessionFID(c)
	if fid == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Bitte zuerst anmelden."})
		return
	}
	var r driveRide
	if err := c.ShouldBindJSON(&r); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if len(r.Stops) < 2 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Mindestens Start und Ziel angeben."})
		return
	}
	if len(r.Stops) > 12 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Höchstens 12 Halte."})
		return
	}
	if r.Kind != "goods" {
		r.Kind = "person"
	}
	// Strecke immer SELBST berechnen – nicht aus dem Körper übernehmen.
	route := s.routeFor(c.Request.Context(), r.Stops)
	r.DistanceKm, r.DurationMin, r.RouteSource = route.DistanceKm, route.DurationMin, route.Source
	r.Geometry = route.Geometry

	r.CustomerFID = fid
	r.CustomerName = s.displayNameFor(fid)
	r.Status = "open"
	r.DriverFID = ""
	r.PriceFND = 0
	r.CreatedAt = time.Now()
	r.ID = "ride:" + fmt.Sprintf("%d", time.Now().UnixNano())
	r.EstimateFND, r.EstimateName, r.EstimateCount = s.schaetzePreis(r.Stops[0], r.DistanceKm)

	rec := &storage.Record{
		ID:        r.ID,
		Type:      storage.RecordRide,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
		Data:      toMap(r),
	}
	if s.node != nil {
		rec.OwnerID = s.node.ID().String()
		if sig, err := s.node.SignData(rec.ZumUnterschreiben()); err == nil {
			rec.Signature = sig
		}
	}
	if err := s.store.Put(rec); err != nil {
		s.internalError(c, err)
		return
	}
	s.drivePublish(rec)
	// R788: Fahrer benachrichtigen – bisher erfuhr niemand von einem neuen
	// Gesuch, außer er sah selbst nach.
	s.driveNeuesGesuchMelden(&r)
	c.JSON(http.StatusOK, gin.H{"ok": true, "ride": r})
}

// driveNeuesGesuchMelden benachrichtigt die passenden Fahrer (R788).
//
// Direktbuchung: nur der gebuchte Fahrer, Ereignis "gebucht".
// Öffentliches Gesuch: alle Fahrer, die
//   - gerade Aufträge annehmen (Active),
//   - den Startpunkt in ihrem Einsatzgebiet haben,
//   - Ware transportieren, falls es um Ware geht,
//   - genug Plätze haben, falls Personen fahren.
// Höchstens die zwanzig nächsten – ein Gesuch in einer Großstadt soll nicht
// jeden Fahrer im Umkreis gleichzeitig wecken.
func (s *Server) driveNeuesGesuchMelden(r *driveRide) {
	if r == nil || len(r.Stops) == 0 || s.store == nil {
		return
	}
	daten := toMap(r)
	go func() {
		defer func() { _ = recover() }()
		if ziel := strings.ToLower(strings.TrimSpace(r.TargetDriver)); ziel != "" {
			s.driveAnFahrerMelden(ziel, "gebucht", daten)
			return
		}
		recs, err := s.aktiveFahrer()
		if err != nil {
			return
		}
		start := r.Stops[0]
		type kandidat struct {
			fid  string
			dist float64
		}
		var liste []kandidat
		for _, d := range recs {
			if d.FID == "" ||
				strings.EqualFold(d.FID, r.CustomerFID) {
				continue // nicht verfügbar, oder der Kunde selbst
			}
			if r.Kind == "goods" && !d.Goods {
				continue
			}
			if r.Kind != "goods" && r.Seats > 0 && d.Seats > 0 && d.Seats < r.Seats {
				continue
			}
			radius := d.RadiusKm
			if radius <= 0 {
				radius = 25 // ohne Angabe: übliches Einsatzgebiet, nicht "überall"
			}
			dist := geo.HaversineKm(start.Lat, start.Lon, d.Lat, d.Lon)
			if dist > radius {
				continue
			}
			liste = append(liste, kandidat{strings.ToLower(d.FID), dist})
		}
		sort.Slice(liste, func(i, j int) bool { return liste[i].dist < liste[j].dist })
		if len(liste) > 20 {
			liste = liste[:20]
		}
		for _, k := range liste {
			s.driveAnFahrerMelden(k.fid, "neues_gesuch", daten)
		}
		if s.log != nil {
			s.log.Info("Neues Fahrtgesuch gemeldet",
				zap.String("ride", r.ID), zap.Int("fahrer", len(liste)))
		}
	}()
}

// driveAnFahrerMelden stellt EINE Meldung an einen Fahrer zu – lokal und an
// seine übrigen Nodes, wie driveNotify es für Kunde und Fahrer tut (R788).
func (s *Server) driveAnFahrerMelden(fid, was string, daten map[string]any) {
	sessionMu.RLock()
	sess := sessionStore[fid]
	sessionMu.RUnlock()
	if sess != nil {
		sess.broadcastWS(gin.H{"type": "drive", "event": was, "ride": daten})
		s.drivePushFor(fid, was, daten)
	}
	s.driveNotifyRemote(fid, was, daten)
}

// POST /rides/:id/accept – Fahrer nimmt an; das Gesuch wird gesperrt.
func (s *Server) driveAcceptRide(c *gin.Context) {
	fid := s.sessionFID(c)
	if fid == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Bitte zuerst anmelden."})
		return
	}
	driveLockMu.Lock()
	defer driveLockMu.Unlock()

	rec, r, err := s.driveLoadRide(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	// Gehört die Fahrt einem anderen Node? Dann dorthin weiterreichen (R644) –
	// nur der Besitzer kann eine gültig signierte Fassung erzeugen.
	if !s.driveIsOwner(rec) {
		preis, eta := s.driveAngebotFuer(fid, r)
		if s.driveForward(c, rec, "accept", map[string]any{"price_fnd": preis, "eta_min": eta}) {
			return
		}
	}
	if r.Status != "open" {
		c.JSON(http.StatusConflict, gin.H{
			"error": "Dieses Gesuch ist bereits vergeben."})
		return
	}
	if strings.EqualFold(r.CustomerFID, fid) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Das eigene Gesuch kann man nicht annehmen."})
		return
	}
	if r.TargetDriver != "" && !strings.EqualFold(r.TargetDriver, fid) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Dieses Gesuch richtet sich an einen anderen Fahrer."})
		return
	}
	// Preis aus dem Fahrerprofil festhalten – damit er später feststeht.
	r.PriceFND, _ = s.driveAngebotFuer(fid, r)
	jetzt := time.Now()
	r.Status = "locked"
	r.DriverFID = fid
	r.DriverName = s.displayNameFor(fid) // damit der Kunde sieht, wer fährt
	r.LockedAt = &jetzt
	// Voraussichtliche Ankunft am ersten Halt (R643).
	if drec, derr := s.store.Get(storage.RecordDriver, "driver:"+fid); derr == nil && drec != nil {
		if d := driverFromRecord(drec); d != nil && (d.Lat != 0 || d.Lon != 0) && len(r.Stops) > 0 {
			km := geo.HaversineKm(d.Lat, d.Lon, r.Stops[0].Lat, r.Stops[0].Lon) * 1.25
			r.EtaMin = fahrzeitMin(km, 2)
			an := jetzt.Add(time.Duration(r.EtaMin) * time.Minute)
			r.EtaAt = &an
		}
	}
	s.driveSaveRide(rec, r)
	s.driveNotify(r, "angenommen")
	c.JSON(http.StatusOK, gin.H{"ok": true, "ride": r})
}

func (s *Server) driveReleaseRide(c *gin.Context) {
	s.driveChangeStatus(c, "release", func(r *driveRide, me string) error {
		if !strings.EqualFold(r.DriverFID, me) {
			return fmt.Errorf("nur der zugeteilte Fahrer kann freigeben")
		}
		r.Status, r.DriverFID, r.DriverName, r.LockedAt, r.PriceFND = "open", "", "", nil, 0
		return nil
	})
}

func (s *Server) driveDoneRide(c *gin.Context) {
	s.driveChangeStatus(c, "done", func(r *driveRide, me string) error {
		if !strings.EqualFold(r.CustomerFID, me) && !strings.EqualFold(r.DriverFID, me) {
			return fmt.Errorf("nur Kunde oder Fahrer können abschließen")
		}
		jetzt := time.Now()
		r.Status, r.DoneAt = "done", &jetzt
		return nil
	})
}

func (s *Server) driveCancelRide(c *gin.Context) {
	s.driveChangeStatus(c, "cancel", func(r *driveRide, me string) error {
		if !strings.EqualFold(r.CustomerFID, me) {
			return fmt.Errorf("nur der Kunde kann das Gesuch zurückziehen")
		}
		r.Status = "cancelled"
		return nil
	})
}

func (s *Server) driveChangeStatus(c *gin.Context, aktion string, fn func(*driveRide, string) error) {
	me := s.sessionFID(c)
	if me == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Bitte zuerst anmelden."})
		return
	}
	driveLockMu.Lock()
	defer driveLockMu.Unlock()
	rec, r, err := s.driveLoadRide(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	if !s.driveIsOwner(rec) {
		if s.driveForward(c, rec, aktion, nil) {
			return
		}
	}
	if err := fn(r, me); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return
	}
	s.driveSaveRide(rec, r)
	// Beide Seiten über den neuen Stand informieren (R643).
	switch r.Status {
	case "open":
		s.driveNotify(r, "freigegeben")
	case "done":
		s.driveNotify(r, "abgeschlossen")
	case "cancelled":
		s.driveNotify(r, "zurückgezogen")
	}
	// R780: Erledigtes SOFORT entfernen, nicht erst beim nächsten Durchlauf.
	//
	// Die Benachrichtigung geht vorher raus – sie trägt die Daten bereits in
	// sich, und die Antwort unten ebenfalls. Danach hat der Eintrag keinen
	// Zweck mehr.
	//
	// Nur eigene Einträge: Ein Löschvermerk für ein fremdes Gesuch würde beim
	// Abgleich ohnehin verworfen (dieselbe Regel wie im Aufräumdurchlauf).
	if r.Status == "done" || r.Status == "cancelled" {
		if rec.OwnerID == "" || rec.OwnerID == me {
			if err := s.store.Delete(storage.RecordRide, rec.ID); err == nil && s.log != nil {
				s.log.Info("Fahrt nach Abschluss entfernt",
					zap.String("id", rec.ID), zap.String("status", r.Status))
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "ride": r})
}

func (s *Server) driveLoadRide(id string) (*storage.Record, *driveRide, error) {
	rec, err := s.store.Get(storage.RecordRide, id)
	if err != nil || rec == nil || rec.DeletedAt != nil {
		return nil, nil, fmt.Errorf("Gesuch nicht gefunden")
	}
	r := rideFromRecord(rec)
	if r == nil {
		return nil, nil, fmt.Errorf("Gesuch nicht lesbar")
	}
	return rec, r, nil
}

func (s *Server) driveSaveRide(rec *storage.Record, r *driveRide) {
	// Sicherheitsnetz (R645): Nur der Besitzer-Node darf neu signieren. Jeder
	// Aufrufer prüft das bereits, aber ein künftiger könnte es vergessen – und
	// der Fehler wäre wieder unsichtbar, weil die Fassung erst beim Abgleich
	// verworfen wird.
	if !s.driveIsOwner(rec) {
		if s.log != nil {
			s.log.Error("Fahrt gehört einem anderen Node – nicht gespeichert",
				zap.String("ride", rec.ID), zap.String("besitzer", rec.OwnerID))
		}
		return
	}
	rec.Data = toMap(r)
	rec.UpdatedAt = time.Now()
	if s.node != nil {
		if sig, err := s.node.SignData(rec.ZumUnterschreiben()); err == nil {
			rec.Signature = sig
		}
	}
	_ = s.store.Put(rec)
	s.drivePublish(rec)
}

// drivePublish macht eine Änderung sofort im Netz bekannt.
func (s *Server) drivePublish(rec *storage.Record) {
	if s.node == nil {
		return
	}
	data, err := marshalRecord(rec)
	if err != nil {
		return
	}
	topic := "fundus.drive"
	go func() {
		defer func() { _ = recover() }()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = s.node.Publish(ctx, topic, data)
	}()
}

// driveLockMu serialisiert das Annehmen: Zwei Fahrer dürfen nicht gleichzeitig
// dasselbe Gesuch sperren.
var driveLockMu sync.Mutex

// plzCentroid: Koordinaten einer Postleitzahl, offline aus der Tabelle des
// Energie-Netzes. Kein externer Dienst nötig.
func plzCentroid(plz string) (float64, float64) {
	return grid.PLZCentroid(strings.TrimSpace(plz))
}

// displayNameFor liefert den hinterlegten Anzeigenamen oder die gekürzte ID.
func (s *Server) displayNameFor(fid string) string {
	if r, ok := s.nameRecordOf(fid); ok && strings.TrimSpace(r.Name) != "" {
		return r.Name
	}
	if len(fid) > 10 {
		return fid[:10] + "…"
	}
	return fid
}

// ── Bewertung eines Fahrers (R635) ──────────────────────────────────────────
// Verankert an einer ABGESCHLOSSENEN Fahrt: Nur wer wirklich gefahren ist bzw.
// mitgefahren ist, kann bewerten – dasselbe Prinzip wie beim Marktplatz, wo die
// Bewertung an eine Hinterlegung auf der Chain gebunden ist.

func (s *Server) driveRateDriver(c *gin.Context) {
	me := s.sessionFID(c)
	if me == "" {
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
	kommentar := strings.TrimSpace(strings.ReplaceAll(req.Comment, "\r", ""))
	if len([]rune(kommentar)) > 500 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Kommentar höchstens 500 Zeichen."})
		return
	}
	_, r, err := s.driveLoadRide(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	if r.Status != "done" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Erst nach Abschluss der Fahrt bewertbar."})
		return
	}
	// Wer darf wen bewerten? Kunde bewertet Fahrer, Fahrer bewertet Kunde.
	var subjekt string
	switch {
	case strings.EqualFold(r.CustomerFID, me):
		subjekt = r.DriverFID
	case strings.EqualFold(r.DriverFID, me):
		subjekt = r.CustomerFID
	default:
		c.JSON(http.StatusForbidden, gin.H{"error": "Nur die Beteiligten dieser Fahrt können bewerten."})
		return
	}
	if subjekt == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Diese Fahrt hat keinen Gegenpart."})
		return
	}
	data := map[string]any{
		"kind":    "drive",
		"ride_id": r.ID,
		"subject": strings.ToLower(subjekt),
		"author":  strings.ToLower(me),
		"stars":   req.Stars,
		"comment": kommentar,
		"ts":      time.Now().Unix(),
	}
	rec := &storage.Record{
		ID:        "rating-drive-" + strings.TrimPrefix(r.ID, "ride:") + "-" + strings.ToLower(me),
		Type:      storage.RecordRating,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
		Data:      data,
	}
	if s.node != nil {
		rec.OwnerID = s.node.ID().String()
		if sig, err := s.node.SignData(rec.ZumUnterschreiben()); err == nil {
			rec.Signature = sig
		}
	}
	if err := s.store.Put(rec); err != nil {
		s.internalError(c, err)
		return
	}
	s.drivePublish(rec)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// ── Bezahlung (R636) ────────────────────────────────────────────────────────
// Zwei Wege, der Kunde entscheidet:
//
//  1. Über die Chain: Der Betrag wird wie im Marktplatz hinterlegt und erst
//     freigegeben, wenn der Kunde die Fahrt bestätigt. Der Kunde legt die
//     Hinterlegung über den bestehenden Escrow-Endpunkt an und verknüpft sie
//     danach hier mit der Fahrt.
//  2. Bar: Der FAHRER quittiert, dass er bar bezahlt wurde. Das ist nur eine
//     Notiz an der Fahrt – Geld fließt dabei nicht über Fundus. Deshalb darf
//     auch nur der Fahrer quittieren: Er ist derjenige, der den Erhalt
//     bestätigen kann.

// POST /rides/:id/escrow – Hinterlegung mit der Fahrt verknüpfen.
func (s *Server) driveLinkEscrow(c *gin.Context) {
	me := s.sessionFID(c)
	if me == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Bitte zuerst anmelden."})
		return
	}
	var req struct {
		EscrowID string `json:"escrow_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.EscrowID) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Escrow-Kennung fehlt."})
		return
	}
	driveLockMu.Lock()
	defer driveLockMu.Unlock()
	rec, r, err := s.driveLoadRide(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	if !s.driveIsOwner(rec) {
		if s.driveForward(c, rec, "escrow", map[string]any{"escrow_id": req.EscrowID}) {
			return
		}
	}
	if !strings.EqualFold(r.CustomerFID, me) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Nur der Kunde kann bezahlen."})
		return
	}
	if r.DriverFID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Erst wenn ein Fahrer zugesagt hat."})
		return
	}
	r.PaymentMode = "escrow"
	r.EscrowID = strings.ToLower(strings.TrimSpace(req.EscrowID))
	r.PaidFND = r.PriceFND // hinterlegter Betrag, wird nach der Fahrt ausgezahlt
	s.driveSaveRide(rec, r)
	s.driveNotify(r, "hinterlegt") // R645: fehlte auf dem lokalen Weg
	c.JSON(http.StatusOK, gin.H{"ok": true, "ride": r})
}

// POST /rides/:id/paid – Direktzahlung vermerken (R642).
// Der Kunde hat dem Fahrer den Betrag unmittelbar überwiesen (Chain-Transfer
// mit seinen Seed-Wörtern). Hier wird nur FESTGEHALTEN, dass das geschehen ist;
// das Geld ist zu diesem Zeitpunkt bereits unterwegs. Im Unterschied zur
// Hinterlegung gibt es keine Rückhaltung – darauf weist die Oberfläche hin.
func (s *Server) driveDirectPaid(c *gin.Context) {
	me := s.sessionFID(c)
	if me == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Bitte zuerst anmelden."})
		return
	}
	var req struct {
		AmountFND float64 `json:"amount_fnd"`
		TxHash    string  `json:"tx"`
	}
	_ = c.ShouldBindJSON(&req)

	driveLockMu.Lock()
	defer driveLockMu.Unlock()
	rec, r, err := s.driveLoadRide(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	if !s.driveIsOwner(rec) {
		if s.driveForward(c, rec, "paid", map[string]any{"amount_fnd": req.AmountFND, "tx": req.TxHash}) {
			return
		}
	}
	if !strings.EqualFold(r.CustomerFID, me) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Nur der Kunde kann die Zahlung vermerken."})
		return
	}
	jetzt := time.Now()
	r.PaymentMode = "direct"
	r.PaidAt = &jetzt
	r.PaidFND = rund2(req.AmountFND)
	if r.PaidFND <= 0 {
		r.PaidFND = r.PriceFND
	}
	r.EscrowID = strings.TrimSpace(req.TxHash) // Transaktion als Beleg
	s.driveSaveRide(rec, r)
	if s.log != nil {
		s.log.Info("Fahrt direkt bezahlt", zap.String("ride", r.ID), zap.Float64("fnd", r.PaidFND))
	}
	s.driveNotify(r, "bezahlt")
	c.JSON(http.StatusOK, gin.H{"ok": true, "ride": r})
}

// POST /rides/:id/cash – der Fahrer quittiert Barzahlung.
func (s *Server) driveCashPaid(c *gin.Context) {
	me := s.sessionFID(c)
	if me == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Bitte zuerst anmelden."})
		return
	}
	var req struct {
		AmountFND float64 `json:"amount_fnd"`
	}
	_ = c.ShouldBindJSON(&req)

	driveLockMu.Lock()
	defer driveLockMu.Unlock()
	rec, r, err := s.driveLoadRide(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	if !s.driveIsOwner(rec) {
		if s.driveForward(c, rec, "cash", map[string]any{"amount_fnd": req.AmountFND}) {
			return
		}
	}
	if !strings.EqualFold(r.DriverFID, me) {
		c.JSON(http.StatusForbidden, gin.H{
			"error": "Nur der Fahrer kann den Erhalt des Bargelds quittieren."})
		return
	}
	jetzt := time.Now()
	r.PaymentMode = "cash"
	r.PaidAt = &jetzt
	if req.AmountFND > 0 {
		r.PaidFND = rund2(req.AmountFND)
	} else {
		r.PaidFND = r.PriceFND
	}
	if r.Status == "locked" {
		r.Status = "done"
		r.DoneAt = &jetzt
	}
	s.driveSaveRide(rec, r)
	s.driveNotify(r, "bezahlt") // R645: fehlte auf dem lokalen Weg
	if s.log != nil {
		s.log.Info("Barzahlung quittiert", zap.String("ride", r.ID), zap.Float64("fnd", r.PaidFND))
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "ride": r})
}

// driveDriverWallet löst die Wallet-Adresse des Fahrers auf – der Kunde braucht
// sie, um die Hinterlegung anzulegen.
func (s *Server) driveDriverWallet(c *gin.Context) {
	_, r, err := s.driveLoadRide(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	if r.DriverFID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Noch kein Fahrer zugeteilt."})
		return
	}
	addr, _, aerr := s.resolvePayee(r.DriverFID)
	if aerr != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "Wallet des Fahrers nicht auffindbar: " + aerr.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"driver_fid": r.DriverFID,
		"wallet":     addr.Hex(),
		"price_fnd":  r.PriceFND,
	})
}

// schaetzePreis rechnet aus, was die Fahrt beim nächstgelegenen Fahrer kosten
// würde (R639). Zurück kommen Betrag, dessen Name und wie viele Fahrer mit
// hinterlegten Preisen es überhaupt gibt.
func (s *Server) schaetzePreis(start DriveStop, km float64) (float64, string, int) {
	recs, err := s.aktiveFahrer()
	if err != nil {
		return 0, "", 0
	}
	type kandidat struct {
		d    *driveDriver
		dist float64
	}
	var liste []kandidat
	for _, d := range recs {
		if d.PerKmFND <= 0 {
			continue
		}
		dist := 0.0
		if (d.Lat != 0 || d.Lon != 0) && (start.Lat != 0 || start.Lon != 0) {
			dist = geo.HaversineKm(d.Lat, d.Lon, start.Lat, start.Lon)
			// Außerhalb des Einsatzgebiets kommt er ohnehin nicht.
			if d.RadiusKm > 0 && dist > d.RadiusKm {
				continue
			}
		}
		liste = append(liste, kandidat{d, dist})
	}
	if len(liste) == 0 {
		return 0, "", 0
	}
	sort.Slice(liste, func(i, j int) bool { return liste[i].dist < liste[j].dist })
	n := liste[0]
	gesamt, _, _ := drivePrice(n.d, km, n.dist)
	return gesamt, n.d.Name, len(liste)
}

// ── Aufräumen (R642) ────────────────────────────────────────────────────────
// Abgeschlossene und zurückgezogene Fahrten verschwinden nach 24 Stunden.
// Sie sind dann erledigt; was bleiben muss – die Bewertung und, bei Zahlung
// über die Chain, der Zahlungsvorgang selbst – liegt ohnehin woanders.

// R780: Keine Aufbewahrung mehr.
//
// Erledigte und zurückgezogene Fahrten standen 24 Stunden in der Liste herum.
// Sie sind für niemanden mehr von Nutzen: Der Kunde hat seine Fahrt, der
// Fahrer auch, und in der Übersicht verdecken sie die offenen Gesuche.
//
// Null bedeutet: beim nächsten Durchlauf weg. Der Durchlauf bleibt bestehen,
// weil er auch Altbestände erwischt und Fahrten, deren Statuswechsel auf einem
// anderen Node stattfand.
// Typisiert, nicht blank 0: driveKeepDone.String() unten braucht eine
// time.Duration – eine untypisierte Konstante hat keine Methoden.
const driveKeepDone time.Duration = 0

func (s *Server) driveCleanupLoop() {
	defer func() {
		if r := recover(); r != nil {
			if s.log != nil {
				s.log.Error("Drive-Aufräumen abgebrochen", zap.Any("grund", r))
			}
			time.Sleep(time.Hour)
			go s.driveCleanupLoop()
		}
	}()
	time.Sleep(2 * time.Minute) // nach dem Start erst zur Ruhe kommen
	for {
		s.driveCleanupOnce()
		time.Sleep(time.Hour)
	}
}

func (s *Server) driveCleanupOnce() {
	if s.store == nil {
		return
	}
	recs, err := s.store.List(storage.RecordRide)
	if err != nil {
		return
	}
	grenze := time.Now().Add(-driveKeepDone)
	me := s.nodeID()
	entfernt := 0
	for _, rec := range recs {
		if rec == nil || rec.DeletedAt != nil || rec.Data == nil {
			continue
		}
		// Nur eigene Einträge löschen: Ein Löschvermerk eines fremden Nodes
		// würde beim Abgleich ohnehin verworfen (gleiche Regel wie bei
		// Angeboten, siehe R618).
		if rec.OwnerID != "" && rec.OwnerID != me {
			continue
		}
		r := rideFromRecord(rec)
		if r == nil || (r.Status != "done" && r.Status != "cancelled") {
			continue
		}
		// Maßgeblich ist der Abschluss, ersatzweise die letzte Änderung.
		wann := rec.UpdatedAt
		if r.DoneAt != nil {
			wann = *r.DoneAt
		}
		if wann.After(grenze) {
			continue
		}
		if s.store.Delete(storage.RecordRide, rec.ID) == nil {
			entfernt++
		}
	}
	if entfernt > 0 && s.log != nil {
		s.log.Info("Erledigte Fahrten entfernt", zap.Int("anzahl", entfernt),
			zap.String("älter_als", driveKeepDone.String()))
	}
}

// ── Benachrichtigung und Livestandort (R643) ────────────────────────────────
// Bisher erfuhr der Kunde erst beim Neuladen, dass ein Fahrer zugesagt hat.
// Jetzt geht die Nachricht sofort raus: über die offene Verbindung, wenn die
// Seite gerade offen ist, und zusätzlich als Push, wenn nicht.

// driveNotify schickt eine Statusänderung an BEIDE Beteiligten.
// Lokal angemeldete Nutzer erreicht sie direkt; alle anderen über ihre eigenen
// Nodes (R646) – Push-Anmeldungen und offene Verbindungen liegen nämlich nur
// dort, wo sich jemand angemeldet hat.
func (s *Server) driveNotify(r *driveRide, was string) {
	if r == nil || was == "" {
		return
	}
	// Nur Ereignisse, für die es überhaupt etwas zu sagen gibt (R647).
	if !driveBekanntesEreignis(was) {
		return
	}
	daten := toMap(r)
	go func() {
		defer func() { _ = recover() }()
		gesehen := map[string]bool{}
		for _, fid := range []string{r.CustomerFID, r.DriverFID} {
			if fid == "" {
				continue
			}
			fid = strings.ToLower(fid)
			if gesehen[fid] {
				continue // Kunde und Fahrer sind dieselbe Person
			}
			gesehen[fid] = true
			sessionMu.RLock()
			sess := sessionStore[fid]
			sessionMu.RUnlock()
			if sess != nil {
				sess.broadcastWS(gin.H{"type": "drive", "event": was, "ride": daten})
				s.drivePushFor(fid, was, daten)
			}
			// Immer auch an die ÜBRIGEN Nodes des Nutzers: Er kann auf mehreren
			// Geräten angemeldet sein, und auf diesem hier vielleicht gar nicht.
			s.driveNotifyRemote(fid, was, daten)
		}
	}()
}

// drivePushFor verschickt die Push-Meldung, die zu diesem Ereignis und dieser
// Rolle passt. In EINER Funktion, damit lokaler und entfernter Weg denselben
// Text senden.
func (s *Server) drivePushFor(fid, was string, ride map[string]any) {
	fid = strings.ToLower(fid)
	txt := func(k string) string { v, _ := ride[k].(string); return v }
	zahl := func(k string) float64 { v, _ := toFloatOK(ride[k]); return v }
	istKunde := strings.EqualFold(txt("customer_fid"), fid)
	rid := txt("id")

	switch was {
	case "angenommen":
		if !istKunde {
			return // der Fahrer weiß es selbst
		}
		text := txt("driver_name") + " übernimmt deine Fahrt"
		if m := zahl("eta_min"); m > 0 {
			text += fmt.Sprintf(" – da in etwa %.0f Minuten", m)
		}
		if p := zahl("price_fnd"); p > 0 {
			text += fmt.Sprintf(" (%.2f FND)", p)
		}
		s.pushNotify(fid, "Fahrer gefunden", text, "/drive", "drive-"+rid, true)
	case "freigegeben":
		if istKunde {
			s.pushNotify(fid, "Fahrt wieder offen",
				"Der Fahrer hat die Fahrt zurückgegeben.", "/drive", "drive-"+rid, false)
		}
	case "zurückgezogen":
		if !istKunde {
			s.pushNotify(fid, "Fahrt zurückgezogen",
				"Der Kunde hat das Gesuch zurückgezogen.", "/drive", "drive-"+rid, false)
		}
	case "abgeschlossen":
		s.pushNotify(fid, "Fahrt abgeschlossen",
			"Die Fahrt wurde als erledigt markiert.", "/drive", "drive-"+rid, false)
	case "hinterlegt":
		if !istKunde {
			s.pushNotify(fid, "Betrag hinterlegt",
				fmt.Sprintf("%.2f FND liegen bereit und werden nach der Fahrt ausgezahlt.", zahl("paid_fnd")),
				"/drive", "drive-"+rid, false)
		}
	case "bezahlt":
		// Den Erhalt meldet man dem jeweils anderen.
		if txt("payment_mode") == "cash" {
			if istKunde {
				s.pushNotify(fid, "Barzahlung quittiert",
					fmt.Sprintf("Der Fahrer hat %.2f FND bar erhalten.", zahl("paid_fnd")),
					"/drive", "drive-"+rid, false)
			}
			return
		}
		if !istKunde {
			s.pushNotify(fid, "Zahlung eingegangen",
				fmt.Sprintf("%.2f FND für die Fahrt gutgeschrieben.", zahl("paid_fnd")),
				"/drive", "drive-"+rid, true)
		}
	case "neues_gesuch":
		// R788: An verfügbare Fahrer in der Nähe. Dringend, weil das Gesuch
		// an den geht, der zuerst annimmt.
		if istKunde {
			return
		}
		text := driveStreckeKurz(ride)
		if p := zahl("estimate_fnd"); p > 0 {
			text += fmt.Sprintf(" · etwa %.2f FND", p)
		}
		s.pushNotify(fid, "Neues Fahrtgesuch", text, "/drive", "drive-"+rid, true)
	case "gebucht":
		// R788: Ein Fahrgast hat GENAU DIESEN Fahrer gebucht.
		if istKunde {
			return
		}
		text := txt("customer_name") + " möchte mit dir fahren: " + driveStreckeKurz(ride)
		s.pushNotify(fid, "Du wurdest gebucht", text, "/drive", "drive-"+rid, true)
	}
	// "position" bewusst ohne Push – sonst klingelt es im Minutentakt.
}

// driveStreckeKurz fasst Start und Ziel für eine Meldung zusammen (R788).
func driveStreckeKurz(ride map[string]any) string {
	stops, _ := ride["stops"].([]any)
	label := func(i int) string {
		if i < 0 || i >= len(stops) {
			return ""
		}
		m, _ := stops[i].(map[string]any)
		l, _ := m["label"].(string)
		// Nur den ersten Teil der Adresse – eine Meldung hat wenig Platz.
		if k := strings.Index(l, ","); k > 0 {
			l = l[:k]
		}
		return strings.TrimSpace(l)
	}
	von, nach := label(0), label(len(stops)-1)
	out := von
	if nach != "" && nach != von {
		out += " → " + nach
	}
	if km, ok := toFloatOK(ride["distance_km"]); ok && km > 0 {
		out += fmt.Sprintf(" (%.0f km)", km)
	}
	if out == "" {
		out = "Fahrt"
	}
	return out
}

// POST /rides/:id/position – der Fahrer meldet seinen Standort.
// Freiwillig und nur während einer laufenden Fahrt. Gespeichert wird immer nur
// der ZULETZT gemeldete Punkt, keine Spur – ein Bewegungsprofil entsteht nicht.
func (s *Server) drivePosition(c *gin.Context) {
	me := s.sessionFID(c)
	if me == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Bitte zuerst anmelden."})
		return
	}
	var req struct {
		Lat float64 `json:"lat"`
		Lon float64 `json:"lon"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || (req.Lat == 0 && req.Lon == 0) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Standort fehlt."})
		return
	}
	driveLockMu.Lock()
	defer driveLockMu.Unlock()
	rec, r, err := s.driveLoadRide(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	if !s.driveIsOwner(rec) {
		if s.driveForward(c, rec, "position", map[string]any{"lat": req.Lat, "lon": req.Lon}) {
			return
		}
	}
	if !strings.EqualFold(r.DriverFID, me) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Nur der zugeteilte Fahrer kann seinen Standort melden."})
		return
	}
	if r.Status != "locked" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Nur während einer laufenden Fahrt."})
		return
	}
	jetzt := time.Now()
	r.DriverLat, r.DriverLon, r.DriverSeenAt = req.Lat, req.Lon, &jetzt
	if len(r.Stops) > 0 {
		km := geo.HaversineKm(req.Lat, req.Lon, r.Stops[0].Lat, r.Stops[0].Lon) * 1.25
		r.EtaMin = fahrzeitMin(km, 2)
		an := jetzt.Add(time.Duration(r.EtaMin) * time.Minute)
		r.EtaAt = &an
	}
	s.driveSaveRide(rec, r)
	s.driveNotify(r, "position")
	c.JSON(http.StatusOK, gin.H{"ok": true, "eta_min": r.EtaMin})
}

// driveAngebotFuer rechnet aus, was dieser Fahrer für diese Fahrt verlangt und
// wie lange er bis zum ersten Halt braucht.
func (s *Server) driveAngebotFuer(fid string, r *driveRide) (preis, etaMin float64) {
	drec, err := s.store.Get(storage.RecordDriver, "driver:"+fid)
	if err != nil || drec == nil {
		return 0, 0
	}
	d := driverFromRecord(drec)
	if d == nil {
		return 0, 0
	}
	anfahrt := 0.0
	if len(r.Stops) > 0 && (d.Lat != 0 || d.Lon != 0) {
		anfahrt = geo.HaversineKm(d.Lat, d.Lon, r.Stops[0].Lat, r.Stops[0].Lon)
		etaMin = fahrzeitMin(anfahrt*1.25, 2)
	}
	preis, _, _ = drivePrice(d, r.DistanceKm, anfahrt)
	return preis, etaMin
}

// driveBekanntesEreignis: Alles andere wird nicht gemeldet. Ohne diese Prüfung
// ging für jede Statusänderung etwas raus, auch für solche ohne Text – auf dem
// Gerät kam dann eine leere Meldung an (R647).
func driveBekanntesEreignis(was string) bool {
	switch was {
	case "angenommen", "freigegeben", "zurückgezogen", "abgeschlossen",
		"hinterlegt", "bezahlt", "position",
		"neues_gesuch", "gebucht": // R788
		return true
	}
	return false
}
