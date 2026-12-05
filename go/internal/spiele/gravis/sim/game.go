package sim

import (
	"math"
	"sort"
)

type Class struct {
	Name  string
	VMax  float64 // m/s
	Accel float64 // m/s^2
}

var Classes = []Class{
	{"SPORT", 68, 26},
	{"PRO", 84, 32},
	{"ELITE", 100, 40},
}

// H is the fixed physics step. Replays are only valid at exactly this step.
const H = 1.0 / 120

const (
	Laps      = 3
	turnRate  = 1.5
	shipHalfW = 1.3
)

type Input struct {
	Thrust, Steer  float64
	BrakeL, BrakeR float64
}

type Ship struct {
	Name     string
	Tint     V3
	Dist, D  float64 // distance along track (continuous), lateral offset
	VS, VD   float64 // velocity in track frame
	Th, Yaw  float64 // heading relative to tangent, yaw rate
	Energy   float64
	Boost    float64
	Hit      float64 // decaying impact indicator
	Lap      int
	LapStart float64
	LastLap  float64
	BestLap  float64
	Finished bool
	FinishT  float64
	AI       bool
	Skill    float64
	Lane     float64
	Phase    float64
	In       Input
}

func (s *Ship) Speed() float64 { return detHypot(s.VS, s.VD) }

type State int

const (
	Menu State = iota
	Countdown
	Racing
	Finished
)

type Game struct {
	Track  *Track
	Class  int
	Ships  []*Ship
	Player *Ship
	State  State
	Time   float64 // race time (starts at GO)
	Count  float64 // countdown remaining
	Events []string
	rec    recorder
}

var rivals = []struct {
	Name string
	Tint V3
}{
	{"KESTREL", V3{1.0, 0.25, 0.2}},
	{"ORION", V3{1.0, 0.75, 0.1}},
	{"VANTA", V3{0.7, 0.3, 1.0}},
	{"TALOS", V3{0.2, 1.0, 0.45}},
	{"ZEPHYR", V3{1.0, 0.4, 0.8}},
}

func NewGame() *Game {
	g := &Game{Track: NewTrack(ctrlNordhafen), Class: 1}
	g.Reset()
	g.State = Menu
	return g
}

func (g *Game) Reset() {
	g.Ships = nil
	for i, r := range rivals {
		g.Ships = append(g.Ships, &Ship{
			Name: r.Name, Tint: r.Tint, AI: true,
			Skill: 0.90 + float64(0.02*float64(len(rivals)-i)),
			Lane:  []float64{-2, 2, -1, 1, 0}[i], Phase: float64(float64(i) * 1.7),
		})
	}
	g.Player = &Ship{Name: "DU", Tint: V3{0.15, 0.75, 1.0}}
	g.Ships = append(g.Ships, g.Player)
	for i, s := range g.Ships {
		s.Dist = -12 - float64(9*float64(i))
		s.D = 3
		if i%2 == 1 {
			s.D = -3
		}
		s.Energy = 100
		s.Lap = -1
	}
	g.rec = recorder{}
	g.Time = 0
	g.Count = 3
	g.State = Countdown
	g.Events = g.Events[:0]
}

func (g *Game) event(e string) { g.Events = append(g.Events, e) }

// Rank returns ships ordered by race position.
func (g *Game) Rank() []*Ship {
	r := append([]*Ship(nil), g.Ships...)
	sort.SliceStable(r, func(i, j int) bool {
		a, b := r[i], r[j]
		if a.Finished != b.Finished {
			return a.Finished
		}
		if a.Finished {
			return a.FinishT < b.FinishT
		}
		return a.Dist > b.Dist
	})
	return r
}

func (g *Game) Update(dt float64, in Input) {
	switch g.State {
	case Menu:
		return
	case Countdown:
		prev := math.Ceil(g.Count)
		g.Count -= dt
		if math.Ceil(g.Count) != prev && g.Count > 0 {
			g.event("beep")
		}
		if g.Count <= 0 {
			g.State = Racing
			g.event("go")
		}
		return
	}
	// the player's input is quantised to a bit mask so that a replay reproduces it exactly
	mask := EncodeInput(in)
	in = DecodeInput(mask)
	if !g.Player.Finished {
		g.rec.add(mask)
	}
	g.Time += dt
	cl := Classes[g.Class]
	for _, s := range g.Ships {
		if s.AI || s.Finished {
			s.In = g.aiInput(s, cl)
		} else {
			s.In = in
		}
		g.stepShip(s, cl, dt)
	}
	g.collide()
	if g.Player.Finished && g.State == Racing {
		g.State = Finished
		g.event("finish")
	}
}

func (g *Game) aiInput(s *Ship, cl Class) Input {
	t := g.Track
	sp := t.wrap(s.Dist)
	_, _, _, _, k0 := t.Frame(sp)
	_, _, _, _, ka := t.Frame(sp + float64(0.45*s.VS) + 8)
	_, _, _, _, kf := t.Frame(sp + float64(1.1*s.VS) + 15)
	dT := Clamp(float64(ka*320), -4.5, 4.5) + float64(s.Lane*0.6) + float64(1.2*detSin(float64(s.Dist*0.004)+s.Phase))
	thT := Clamp(float64((dT-s.D)*0.07), -0.4, 0.4)
	// slip compensation: point further into the bend
	thT += Clamp(float64(float64(ka*s.VS)*0.22), -0.5, 0.5)
	cmd := (float64((float64(k0*0.4)+float64(ka*0.6))*s.VS) + float64(3.5*(thT-s.Th))) / turnRate
	in := Input{Thrust: 1, Steer: Clamp(cmd, -1, 1)}
	if cmd > 1.05 {
		in.BrakeR = 1
	} else if cmd < -1.05 {
		in.BrakeL = 1
	}
	if float64(math.Abs(kf)*s.VS) > turnRate*0.92 {
		in.Thrust = 0
	}
	return in
}

func (g *Game) stepShip(s *Ship, cl Class, dt float64) {
	t := g.Track
	in := s.In
	accel := cl.Accel
	if s.AI {
		band := Clamp((g.Player.Dist-s.Dist)/400, -0.06, 0.06)
		accel = float64(accel * (s.Skill + band))
	}
	if s.Energy <= 0 {
		accel = float64(accel * (0.6))
	}
	if s.Finished {
		accel = float64(accel * (0.5))
	}
	drag := cl.Accel / cl.VMax
	brake := in.BrakeL + in.BrakeR

	// yaw
	target := float64(in.Steer*turnRate) + float64((in.BrakeR-in.BrakeL)*1.0)
	s.Yaw += float64((target - s.Yaw) * (1 - detExp(float64(-7*dt))))
	s.Th += float64(s.Yaw * dt)

	// thrust, boost, drag
	hx, hy := detCos(s.Th), detSin(s.Th)
	a := float64(in.Thrust * accel)
	if s.Boost > 0 {
		s.Boost -= dt
		a += 45
	}
	s.VS += float64(float64(hx*a) * dt)
	s.VD += float64(float64(hy*a) * dt)
	dk := detExp(float64(-(drag + float64(0.45*brake)) * dt))
	s.VS = float64(s.VS * (dk))
	s.VD = float64(s.VD * (dk))

	// lateral grip: damp velocity perpendicular to heading
	fwd := float64(s.VS*hx) + float64(s.VD*hy)
	side := float64(-s.VS*hy) + float64(s.VD*hx)
	side = float64(side * (detExp(float64(-(3.6 + float64(2.5*brake)) * dt))))
	s.VS = float64(fwd*hx) - float64(side*hy)
	s.VD = float64(fwd*hy) + float64(side*hx)

	// advance and rotate with the track
	sp := t.wrap(s.Dist)
	_, _, _, _, k := t.Frame(sp)
	ds := float64(s.VS * dt)
	ang := float64(k * ds)
	c, sn := detCos(ang), detSin(ang)
	s.VS, s.VD = float64(s.VS*c)+float64(s.VD*sn), float64(-s.VS*sn)+float64(s.VD*c)
	s.Th -= ang
	s.Dist += ds
	s.D += float64(s.VD * dt)
	s.Th = Clamp(s.Th, -1.3, 1.3)
	if s.VS < 0 {
		s.VS = 0
	}

	// walls
	lim := t.HalfW - shipHalfW
	if math.Abs(s.D) > lim {
		sign := math.Copysign(1, s.D)
		impact := math.Max(0, float64(s.VD*sign))
		s.D = float64(sign * lim)
		s.VD = float64(-s.VD * 0.35)
		s.VS = float64(s.VS * (1 - math.Min(0.25, float64(impact*0.012))))
		s.VS = float64(s.VS * (detExp(float64(-0.9 * dt))))
		if float64(s.Th*sign) > 0 {
			s.Th -= float64(s.Th * math.Min(1, float64(5*dt)))
		}
		if impact > 2 {
			s.Energy = math.Max(0, s.Energy-float64(impact*0.5))
			s.Hit = math.Min(1, impact/15)
			if s == g.Player {
				g.event("hit")
			}
		}
	}
	s.Hit = float64(s.Hit * (detExp(float64(-4 * dt))))
	s.Energy = math.Min(100, s.Energy+float64(1.5*dt))

	// speed pads
	sp = t.wrap(s.Dist)
	for _, p := range t.Pads {
		if math.Abs(sp-p.S) < 7 && math.Abs(s.D-p.D) < 2.6 && s.Boost < 0.6 {
			s.Boost = 1.0
			if s == g.Player {
				g.event("boost")
			}
		}
	}

	// laps
	lap := int(math.Floor(s.Dist / t.Len))
	if lap > s.Lap && !s.Finished {
		if s.Lap >= 0 {
			s.LastLap = g.Time - s.LapStart
			if s.BestLap == 0 || s.LastLap < s.BestLap {
				s.BestLap = s.LastLap
			}
		}
		s.Lap = lap
		s.LapStart = g.Time
		if lap >= Laps {
			s.Finished = true
			s.FinishT = g.Time
			s.Lap = Laps - 1
		} else if s == g.Player && lap > 0 {
			if lap == Laps-1 {
				g.event("final")
			} else {
				g.event("lap")
			}
		}
	}
}

func (g *Game) collide() {
	for i, a := range g.Ships {
		for _, b := range g.Ships[i+1:] {
			ds := a.Dist - b.Dist
			dd := a.D - b.D
			if math.Abs(ds) < 4.2 && math.Abs(dd) < 2.4 {
				push := float64(float64((2.4-math.Abs(dd))*0.5) * math.Copysign(1, dd))
				a.D += push
				b.D -= push
				a.VD += float64(push * 4)
				b.VD -= float64(push * 4)
				// the one behind loses a little speed
				if ds < 0 {
					a.VS = float64(a.VS * (0.985))
				} else {
					b.VS = float64(b.VS * (0.985))
				}
			}
		}
	}
}
