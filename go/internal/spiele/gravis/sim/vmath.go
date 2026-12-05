package sim

import "math"

type V3 struct{ X, Y, Z float64 }

func (a V3) Add(b V3) V3      { return V3{a.X + b.X, a.Y + b.Y, a.Z + b.Z} }
func (a V3) Sub(b V3) V3      { return V3{a.X - b.X, a.Y - b.Y, a.Z - b.Z} }
func (a V3) Mul(f float64) V3 { return V3{float64(a.X * f), float64(a.Y * f), float64(a.Z * f)} }
func (a V3) Dot(b V3) float64 { return float64(a.X*b.X) + float64(a.Y*b.Y) + float64(a.Z*b.Z) }
func (a V3) Cross(b V3) V3 {
	return V3{float64(a.Y*b.Z) - float64(a.Z*b.Y), float64(a.Z*b.X) - float64(a.X*b.Z), float64(a.X*b.Y) - float64(a.Y*b.X)}
}
func (a V3) Len() float64 { return math.Sqrt(a.Dot(a)) }
func (a V3) Norm() V3 {
	l := a.Len()
	if l < 1e-12 {
		return V3{0, 1, 0}
	}
	return a.Mul(1 / l)
}
func Lerp3(a, b V3, t float64) V3 { return a.Add(b.Sub(a).Mul(t)) }
func Clamp(x, lo, hi float64) float64 {
	if x < lo {
		return lo
	}
	if x > hi {
		return hi
	}
	return x
}

// M4 is a column-major 4x4 matrix.
type M4 [16]float32

func Ident() M4 { return M4{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1} }

func Perspective(fovy, aspect, near, far float64) M4 {
	f := 1 / detTan(fovy/2)
	var m M4
	m[0] = float32(f / aspect)
	m[5] = float32(f)
	m[10] = float32((far + near) / (near - far))
	m[11] = -1
	m[14] = float32(float64(float64(2*far)*near) / (near - far))
	return m
}

func LookAt(eye, at, up V3) M4 {
	f := at.Sub(eye).Norm()
	s := f.Cross(up).Norm()
	u := s.Cross(f)
	return M4{
		float32(s.X), float32(u.X), float32(-f.X), 0,
		float32(s.Y), float32(u.Y), float32(-f.Y), 0,
		float32(s.Z), float32(u.Z), float32(-f.Z), 0,
		float32(-s.Dot(eye)), float32(-u.Dot(eye)), float32(f.Dot(eye)), 1,
	}
}

func (a M4) Mul(b M4) M4 {
	var c M4
	for col := 0; col < 4; col++ {
		for row := 0; row < 4; row++ {
			var s float32
			for k := 0; k < 4; k++ {
				s += a[k*4+row] * b[col*4+k]
			}
			c[col*4+row] = s
		}
	}
	return c
}

// basis builds a model matrix from three axis vectors and a position.
func Basis(x, y, z, p V3) M4 {
	return M4{
		float32(x.X), float32(x.Y), float32(x.Z), 0,
		float32(y.X), float32(y.Y), float32(y.Z), 0,
		float32(z.X), float32(z.Y), float32(z.Z), 0,
		float32(p.X), float32(p.Y), float32(p.Z), 1,
	}
}
