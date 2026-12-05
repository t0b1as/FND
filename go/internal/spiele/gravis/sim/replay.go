package sim

import "math"

// A replay is the player's input, one bit mask per physics step, run-length
// encoded as [mask, countLo, countHi] triples. Because the simulation is
// deterministic, anyone can recompute the finish time from it.

const (
	inThrust = 1 << iota
	inLeft
	inRight
	inBrakeL
	inBrakeR
)

const (
	MaxReplaySteps = 120 * 600 // ten minutes
	MaxReplayBytes = 48 * 1024
)

func EncodeInput(in Input) byte {
	var m byte
	if in.Thrust > 0.5 {
		m |= inThrust
	}
	if in.Steer < -0.5 {
		m |= inLeft
	}
	if in.Steer > 0.5 {
		m |= inRight
	}
	if in.BrakeL > 0.5 {
		m |= inBrakeL
	}
	if in.BrakeR > 0.5 {
		m |= inBrakeR
	}
	return m
}

func DecodeInput(m byte) Input {
	b := func(bit byte) float64 {
		if m&bit != 0 {
			return 1
		}
		return 0
	}
	return Input{Thrust: b(inThrust), Steer: b(inRight) - b(inLeft), BrakeL: b(inBrakeL), BrakeR: b(inBrakeR)}
}

type recorder struct {
	data  []byte
	last  byte
	count int
}

func (r *recorder) flush() {
	if r.count > 0 {
		r.data = append(r.data, r.last, byte(r.count), byte(r.count>>8))
		r.count = 0
	}
}

func (r *recorder) add(m byte) {
	if r.count > 0 && (m != r.last || r.count == 0xffff) {
		r.flush()
	}
	r.last = m
	r.count++
}

// Replay returns the recorded input of the current race.
func (g *Game) Replay() []byte {
	g.rec.flush()
	return append([]byte(nil), g.rec.data...)
}

// VerifyReplay re-runs a race and returns the player's finish time.
func VerifyReplay(class int, rle []byte) (float64, bool) {
	if class < 0 || class >= len(Classes) || len(rle)%3 != 0 || len(rle) > MaxReplayBytes {
		return 0, false
	}
	g := NewGame()
	g.Class = class
	g.Reset()
	g.State = Racing
	steps := 0
	for i := 0; i < len(rle); i += 3 {
		in := DecodeInput(rle[i])
		n := int(rle[i+1]) | int(rle[i+2])<<8
		for k := 0; k < n; k++ {
			if steps++; steps > MaxReplaySteps {
				return 0, false
			}
			g.Update(H, in)
			g.Events = g.Events[:0]
			if g.Player.Finished {
				return g.Player.FinishT, true
			}
		}
	}
	return 0, false
}

// BotReplay drives the player with the AI controller (quantised to key
// presses) and returns the resulting replay and finish time. Used by tests.
func BotReplay(class int) ([]byte, float64) {
	g := NewGame()
	g.Class = class
	g.Reset()
	g.State = Racing
	for i := 0; i < MaxReplaySteps && !g.Player.Finished; i++ {
		a := g.aiInput(g.Player, Classes[class])
		in := Input{Thrust: a.Thrust, BrakeL: a.BrakeL, BrakeR: a.BrakeR}
		if math.Abs(a.Steer) > 0.35 {
			in.Steer = math.Copysign(1, a.Steer)
		}
		g.Update(H, in)
		g.Events = g.Events[:0]
	}
	return g.Replay(), g.Player.FinishT
}
