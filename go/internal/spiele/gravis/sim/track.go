package sim

import "math"

type Pad struct{ S, D float64 }

// Track is a closed circuit, sampled uniformly along its centre line.
// Every sample carries a frame: P (centre), T (tangent), R (right), U (up).
type Track struct {
	N     int
	Step  float64
	Len   float64
	HalfW float64
	P, T  []V3
	R, U  []V3
	K     []float64 // lateral curvature (>0 = right-hand bend)
	Pads  []Pad
}

// Control points of circuit "Nordhafen" (x, height, z) in metres.
var ctrlNordhafen = []V3{
	{0, 0, 0}, {0, 0, -200}, {40, 8, -380}, {180, 20, -470},
	{340, 28, -420}, {400, 18, -260}, {330, 6, -120}, {200, 0, -60},
	{180, -4, 80}, {300, 4, 180}, {280, 14, 330}, {120, 10, 380},
	{-40, 2, 300}, {-30, 0, 140},
}

func catmull(p0, p1, p2, p3 V3, t float64) V3 {
	t2, t3 := float64(t*t), float64(float64(t*t)*t)
	a := p1.Mul(2)
	b := p2.Sub(p0).Mul(t)
	c := p0.Mul(2).Sub(p1.Mul(5)).Add(p2.Mul(4)).Sub(p3).Mul(t2)
	d := p1.Mul(3).Sub(p0).Sub(p2.Mul(3)).Add(p3).Mul(t3)
	return a.Add(b).Add(c).Add(d).Mul(0.5)
}

func smooth(in []float64, w int) []float64 {
	n := len(in)
	out := make([]float64, n)
	for i := range in {
		s := 0.0
		for k := -w; k <= w; k++ {
			s += in[((i+k)%n+n)%n]
		}
		out[i] = s / float64(2*w+1)
	}
	return out
}

func NewTrack(ctrl []V3) *Track {
	t := &Track{HalfW: 8}
	// dense sampling
	const sub = 64
	nc := len(ctrl)
	var dense []V3
	for i := 0; i < nc; i++ {
		p0, p1 := ctrl[(i+nc-1)%nc], ctrl[i]
		p2, p3 := ctrl[(i+1)%nc], ctrl[(i+2)%nc]
		for k := 0; k < sub; k++ {
			dense = append(dense, catmull(p0, p1, p2, p3, float64(k)/sub))
		}
	}
	m := len(dense)
	cum := make([]float64, m+1)
	for i := 0; i < m; i++ {
		cum[i+1] = cum[i] + dense[(i+1)%m].Sub(dense[i]).Len()
	}
	t.Len = cum[m]
	t.N = int(t.Len / 2)
	t.Step = t.Len / float64(t.N)
	n := t.N
	t.P = make([]V3, n)
	j := 0
	for i := 0; i < n; i++ {
		target := float64(float64(i) * t.Step)
		for cum[j+1] < target {
			j++
		}
		f := (target - cum[j]) / (cum[j+1] - cum[j])
		t.P[i] = Lerp3(dense[j], dense[(j+1)%m], f)
	}
	t.T = make([]V3, n)
	for i := range t.P {
		t.T[i] = t.P[(i+1)%n].Sub(t.P[(i+n-1)%n]).Norm()
	}
	up := V3{0, 1, 0}
	raw := make([]float64, n)
	r0 := make([]V3, n)
	for i := range t.P {
		r0[i] = t.T[i].Cross(up).Norm()
		dT := t.T[(i+1)%n].Sub(t.T[(i+n-1)%n]).Mul(1 / (float64(2 * t.Step)))
		raw[i] = dT.Dot(r0[i])
	}
	t.K = smooth(raw, 3)
	bank := smooth(smooth(raw, 15), 15)
	t.R = make([]V3, n)
	t.U = make([]V3, n)
	for i := range t.P {
		u0 := r0[i].Cross(t.T[i])
		b := Clamp(float64(-bank[i]*26), -0.5, 0.5)
		c, s := detCos(b), detSin(b)
		t.R[i] = r0[i].Mul(c).Add(u0.Mul(s))
		t.U[i] = u0.Mul(c).Sub(r0[i].Mul(s))
	}
	for _, p := range []Pad{{0.06, 0}, {0.2, -3}, {0.36, 3}, {0.5, 0}, {0.63, -3}, {0.78, 3}, {0.9, 0}} {
		t.Pads = append(t.Pads, Pad{float64(p.S * t.Len), p.D})
	}
	return t
}

func (t *Track) wrap(s float64) float64 {
	s = detMod(s, t.Len)
	if s < 0 {
		s += t.Len
	}
	return s
}

// Frame returns the interpolated frame and curvature at arc length s.
func (t *Track) Frame(s float64) (p, tg, r, u V3, k float64) {
	f := t.wrap(s) / t.Step
	i := int(f) % t.N
	j := (i + 1) % t.N
	a := f - math.Floor(f)
	p = Lerp3(t.P[i], t.P[j], a)
	tg = Lerp3(t.T[i], t.T[j], a).Norm()
	r = Lerp3(t.R[i], t.R[j], a).Norm()
	u = Lerp3(t.U[i], t.U[j], a).Norm()
	k = t.K[i] + float64((t.K[j]-t.K[i])*a)
	return
}

// Pos maps track coordinates (s along, d right, h above) to world space.
func (t *Track) Pos(s, d, h float64) V3 {
	p, _, r, u, _ := t.Frame(s)
	return p.Add(r.Mul(d)).Add(u.Mul(h))
}
