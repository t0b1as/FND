package sim

import (
	"math"
	"testing"
)

func TestTrack(t *testing.T) {
	tr := NewTrack(ctrlNordhafen)
	maxK := 0.0
	for _, k := range tr.K {
		maxK = math.Max(maxK, math.Abs(k))
	}
	t.Logf("len=%.0f n=%d maxK=%.4f (r=%.0f m)", tr.Len, tr.N, maxK, 1/maxK)
	// self-intersection check
	min := 1e9
	for i := 0; i < tr.N; i += 2 {
		for j := i + 40; j < tr.N; j += 2 {
			if tr.N-j+i < 40 {
				continue
			}
			d := tr.P[i].Sub(tr.P[j]).Len()
			if d < min {
				min = d
			}
		}
	}
	t.Logf("min distance between distant sections: %.1f m", min)
	if min < 30 {
		t.Fatal("track sections too close")
	}
}

func TestAIRace(t *testing.T) {
	for c := range Classes {
		g := NewGame()
		g.Class = c
		g.Reset()
		g.Player.AI = true
		g.Player.Skill = 1.0
		hits := 0
		for i := 0; i < 120*400; i++ {
			g.Update(H, Input{})
			for _, e := range g.Events {
				if e == "hit" {
					hits++
				}
			}
			g.Events = g.Events[:0]
			if g.State == Finished {
				break
			}
		}
		for _, s := range g.Rank() {
			t.Logf("%s %-8s fin=%v t=%.1f best=%.2f energy=%.0f", Classes[c].Name, s.Name, s.Finished, s.FinishT, s.BestLap, s.Energy)
		}
		t.Logf("player-AI wall hits: %d", hits)
		if !g.Player.Finished {
			t.Fatal("did not finish")
		}
	}
}

func TestReplay(t *testing.T) {
	for c := range Classes {
		rp, ft := BotReplay(c)
		vt, ok := VerifyReplay(c, rp)
		t.Logf("%s: finish=%.6f verified=%.6f ok=%v replay=%d bytes", Classes[c].Name, ft, vt, ok, len(rp))
		if !ok || vt != ft {
			t.Fatal("replay mismatch")
		}
		if _, ok := VerifyReplay(c, rp[:len(rp)/2]); ok {
			t.Fatal("truncated replay accepted")
		}
	}
}
