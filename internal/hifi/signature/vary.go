package signature

import (
	"math"
	"math/cmplx"
)

// Variation is how one look at an entity differs from the same look at another
// moment: what its steady model, a function of aspect only, leaves out. Parts
// vibrate and flex, the ground or the sea below adds mirror images, something
// may stand in the way, and cargo comes and goes. A zero field changes nothing.
//
// Every draw is a function of Seed and the number of the part, so that the RCS
// and the profile of one look agree with each other whenever they are made.
type Variation struct {
	Seed uint64 // of the draws of this look
	// Up is the normal of the ground or sea in body axes, a unit vector; zero is
	// the body's own up. Surface, Screen and Waves stand on it.
	Up [3]float64
	// Level multiplies the power of every part, as a change of load would; 0 is 1.
	Level float64
	// Jitter is the rms of each part's phase, radians: 4π/λ times the rms of its
	// displacement by vibration, flexing and small motions of its own.
	Jitter float64
	// Flicker is the rms of the natural logarithm of each part's amplitude. The
	// mean power of each part stays what it was.
	Flicker float64
	// Changed is the share of parts that are taken away or doubled by the present
	// load, fittings or covers. Load picks which, and stays for one loading.
	Changed float64
	Load    uint64

	Surface *Surface // the ground or sea below, for multipath; nil for none
	Screen  *Screen  // something standing between the entity and the radar
	Waves   *Waves   // crests of waves in front of the low parts of a ship
}

// Surface is what an entity stands or floats on, for the bounces off it.
type Surface struct {
	Sea       bool    // sea water (ε = 53-38j), else dry ground (ε = 5-0.2j)
	Roughness float64 // rms height, m
	// Diffuse is the rms amplitude of the incoherent reflection of a rough
	// surface, over that of a smooth one (Beckmann and Spizzichino 1963; Barton
	// gives up to 0.35 to 0.4 at low grazing angles).
	Diffuse float64
}

// Screen is a wall, bush, berm, building or other vehicle between the entity and
// the radar. Its place is along the ground from the entity's reference point.
type Screen struct {
	Distance float64 // towards the radar, m
	Top      float64 // height above the surface, m
	From, To float64 // where it begins and ends across the line of sight, m to the right
	Pass     float64 // share of the field that gets through it one way
}

// Waves hide what lies low on a ship behind the crest in front of it. Each part
// sees a crest of its own, of Rayleigh distributed height, at an even chance of
// any distance up to half a wavelength.
type Waves struct {
	Crest float64 // rms elevation of the sea, m: a quarter of the significant height
	Reach float64 // half the length of the waves, m
	Pass  float64 // share of the field that gets through a crest one way
}

// With returns the model as it is in one look. The variation must not change
// after.
func (m *Model) With(v *Variation) *Model {
	c := *m
	c.vary = v
	return &c
}

// Airborne reports whether the reference point is the middle of the body, not
// its foot.
func (m *Model) Airborne() bool { return m.shape.airborne }

// floor is the height of the surface in body axes, when the entity stands on it.
func (m *Model) floor() float64 {
	if m.shape.airborne {
		return m.shape.lo[2] * m.scale[2]
	}
	return 0
}

// deeper is how much further away than the entity itself its mirror image in
// the surface can reach, in metres along the line of sight.
func (m *Model) deeper(l Look) float64 {
	v := m.vary
	if v == nil || v.Surface == nil {
		return 0
	}
	x, y, z := l.Unit()
	sin := v.up().dot(vec{x, y, z})
	if sin <= 0 {
		return 0
	}
	return 2 * (m.shape.hi[2]*m.scale[2] - m.floor()) * sin
}

// ground is the surface and what covers the entity in one look.
type ground struct {
	n                vec
	sin, cos, tan    float64 // of the grazing angle above the surface
	floor            float64 // height of the surface on the body's z axis
	mirror, bisector scene   // the look below the surface and the one along it
	down             view    // shadows towards the mirror image
	// The field of one bounce for the polarisation sent and the one received,
	// coherent part and rms of the incoherent part.
	send, back         complex128
	sendRms, backRms   float64
	images             bool
	horizontal, across vec // along the ground towards the radar, and to its right
	lambda             float64
}

// seeVaried lists the parts that are visible in a look, with the variation.
func (m *Model) seeVaried(l Look, w *workspace) {
	v := m.vary
	s := newScene(l)
	w.echoes = w.echoes[:0]
	view := m.shape.view(l.Az, l.El)
	g := m.ground(l, &s)
	level := v.Level
	if level == 0 {
		level = 1
	}
	direct, images := 0.0, 0.0
	for i := range m.shape.parts {
		q := &m.shape.parts[i]
		gain := level
		if v.Changed > 0 {
			if k := mix(v.Load + uint64(i)*0xd1b54a32d192ed03); unit(k) < v.Changed {
				if k&1 == 0 {
					continue // taken away
				}
				gain *= 2 // something more beside it
			}
		}
		r := mix(v.Seed ^ (uint64(i)+1)*0x9e3779b97f4a7c15)
		amp := math.Sqrt(gain)
		if v.Flicker > 0 {
			amp *= math.Exp(v.Flicker*gauss(mix(r+1)) - v.Flicker*v.Flicker)
		}
		jitter := v.Jitter * gauss(r)
		h := mix(m.seed + uint64(i)*0x9e3779b97f4a7c15 + s.seedShift)
		own := func(sigma, sign float64) (float64, float64) {
			if q.flat {
				if sign < 0 {
					return sigma, math.Pi
				}
				return sigma, 0
			}
			return sigma * (0.6 + 0.8*float64(h&1023)/1023), 2 * math.Pi * unit(h)
		}
		seen := view.of(i)
		var pu vec          // where the part is seen from the radar
		var au, pha float64 // its √m² and own phase that way
		if seen > 0 {
			if sigma, sign, at := q.echo(&s); sigma >= 1e-9 {
				sigma, phase := own(sigma, sign)
				e := echo{phase: phase + jitter}
				e.p = vec{at[0] * m.scale[0], at[1] * m.scale[1], at[2] * m.scale[2]}
				t := g.through(v, e.p, r)
				e.amp = seen * math.Sqrt(sigma) * amp * t * t
				e.near = s.u.dot(e.p)
				direct += e.amp * e.amp
				w.echoes = append(w.echoes, e)
				pu, au, pha = e.p, math.Sqrt(sigma), phase
			}
		}
		if !g.images || q.kind == plate || q.kind == dihedral {
			continue // the bounce of a wall on the ground is a part of its own
		}
		down := g.down.of(i)
		if down == 0 {
			continue
		}
		image := func(p vec, c complex128, t float64) {
			e := echo{p: p, phase: jitter + cmplx.Phase(c), amp: amp * cmplx.Abs(c) * t}
			e.near = s.u.dot(e.p)
			if e.amp > 0 {
				images += e.amp * e.amp
				w.echoes = append(w.echoes, e)
			}
		}
		// The diffuse share of both bounces comes from the same patch.
		z := complex(gauss(mix(r+5)), gauss(mix(r+6))) * complex(math.Sqrt(0.5), 0)
		rs, rb := z*complex(g.sendRms, 0), z*complex(g.backRms, 0)
		// The mirror image, lit and seen from below the surface.
		am := 0.0
		if sigma, sign, at := q.echo(&g.mirror); sigma >= 1e-9 {
			sigma, phase := own(sigma, sign)
			am = math.Sqrt(sigma)
			p := vec{at[0] * m.scale[0], at[1] * m.scale[1], at[2] * m.scale[2]}
			if high := g.n.dot(p) - g.floor*g.n[2]; high > 0 {
				t := g.through(v, p.plus(-high, g.n).plus(high/g.tan, g.horizontal), r)
				image(p.plus(-2*high, g.n), (g.send+rs)*(g.back+rb)*cmplx.Rect(down*am, phase), t*t)
			}
		}
		if q.kind == trihedral || au == 0 {
			continue // a corner sends back the way it was lit
		}
		// Out by the surface and back straight, or the other way round. The bounce
		// off the smooth part is a bistatic look, much like one along the ground
		// at the frequency times the cosine of half the angle between (Kell
		// 1965), which keeps the flash of a pole on a road. The rough part comes
		// from many directions at once, so it gets no such flash: the part's
		// strength is the mean of the direct look and the mirror image.
		p, c := pu, cmplx.Rect(math.Sqrt(au*am), pha)*(rs+rb)
		if sigma, sign, at := q.echo(&g.bisector); sigma >= 1e-9 && (g.send != 0 || g.back != 0) {
			sigma, phase := own(sigma, sign)
			p = vec{at[0] * m.scale[0], at[1] * m.scale[1], at[2] * m.scale[2]}
			c += cmplx.Rect(math.Sqrt(sigma), phase) * (g.send + g.back)
		}
		if high := g.n.dot(p) - g.floor*g.n[2]; high > 0 {
			t := g.through(v, p, r) * g.through(v, p.plus(-high, g.n).plus(high/g.tan, g.horizontal), r)
			image(p.plus(-high, g.n), c*complex(math.Sqrt(seen*down), 0), t)
		}
	}
	// The levels of the classes were set to what is measured on real ground and
	// sea, where these bounces are part of it: the mirror images move power
	// around, in range and from look to look, but do not add to it on average.
	if images > 0 && direct > 0 {
		k := math.Sqrt(direct / (direct + images))
		for i := range w.echoes {
			w.echoes[i].amp *= k
		}
	}
}

func (v *Variation) up() vec {
	if n := vec(v.Up); n != (vec{}) {
		return n.unit()
	}
	return up
}

// ground works out what the surface does in a look.
func (m *Model) ground(l Look, s *scene) ground {
	v := m.vary
	g := ground{lambda: s.lambda}
	if v.Surface == nil && v.Screen == nil && v.Waves == nil {
		return g
	}
	g.n, g.floor = v.up(), m.floor()
	g.sin = g.n.dot(s.u)
	if g.sin < 0.02 { // along the ground or from below: nothing to bounce off
		return ground{lambda: s.lambda}
	}
	g.cos = math.Sqrt(1 - g.sin*g.sin)
	g.tan = g.sin / g.cos
	g.horizontal = s.u.plus(-g.sin, g.n).times(1 / g.cos)
	g.across = g.n.cross(g.horizontal)
	if v.Surface == nil {
		return g
	}
	// Fresnel's coefficients, lowered by the roughness for the coherent part
	// (Ament 1953: exp(-g²/2) with g = 4π σh sin ψ / λ); what they lose goes to
	// the diffuse part.
	eps := complex(5, -0.2)
	if v.Surface.Sea {
		eps = 53 - 38i
	}
	root := cmplx.Sqrt(eps - complex(g.cos*g.cos, 0))
	c := complex(g.sin, 0)
	gh, gv := (c-root)/(c+root), (eps*c-root)/(eps*c+root)
	rough := 4 * math.Pi * v.Surface.Roughness * g.sin / s.lambda
	coherent := math.Exp(-rough * rough / 2)
	diffuse := v.Surface.Diffuse * math.Sqrt(max(0, 1-coherent*coherent))
	send, back := gh, gh
	switch s.pol {
	case 'V':
		send, back = gv, gv
	case 'X':
		back = gv
	}
	g.send, g.back = send*complex(coherent, 0), back*complex(coherent, 0)
	g.sendRms, g.backRms = cmplx.Abs(send)*diffuse, cmplx.Abs(back)*diffuse
	if cmplx.Abs(send)*(coherent+3*diffuse) < 1e-3 && cmplx.Abs(back)*(coherent+3*diffuse) < 1e-3 {
		return g
	}
	g.images = true
	// The mirror image is seen from below the surface. A bounce on the way there
	// or back is a bistatic look, which for small and round parts is much like a
	// look along the bisector, here along the ground, at the frequency times the
	// cosine of half the angle between (Kell 1965).
	mu := s.u.plus(-2*g.sin, g.n)
	lk := func(u vec, f float64) Look {
		return Look{Az: math.Atan2(u[1], u[0]) / deg, El: math.Asin(max(-1, min(1, u[2]))) / deg, Frequency: f, Bandwidth: l.Bandwidth, Pol: l.Pol}
	}
	ml := lk(mu, l.Frequency)
	g.mirror = newScene(ml)
	g.down = m.shape.view(ml.Az, ml.El)
	g.bisector = newScene(lk(g.horizontal, l.Frequency*g.cos))
	return g
}

const deg = math.Pi / 180

// through is the share of the field from a place that gets past a screen or the
// waves on the way to the radar, one way. The edge is as wide as the first
// Fresnel zone there.
func (g *ground) through(v *Variation, p vec, r uint64) float64 {
	if g.sin == 0 || v.Screen == nil && v.Waves == nil {
		return 1
	}
	along, high := g.horizontal.dot(p), g.n.dot(p)-g.floor*g.n[2]
	var top, gap, pass float64
	if k := v.Screen; k != nil {
		if across := g.across.dot(p); across < k.From || across > k.To || along >= k.Distance {
			return 1
		}
		top, gap, pass = k.Top, k.Distance-along, k.Pass
	} else {
		k := v.Waves
		top = k.Crest * math.Sqrt(-2*math.Log(max(1e-12, unit(mix(r+3)))))
		gap, pass = k.Reach*unit(mix(r+4)), k.Pass
	}
	below := top - high - gap*g.tan
	soft := math.Sqrt(g.lambda * max(gap, 0.1))
	return 1 - (1-pass)*ramp(below, -soft/2, soft/2)
}

// gauss turns a hash into a number of nearly normal spread, mean 0 and deviation
// 1: the sum of four even ones.
func gauss(h uint64) float64 {
	s := float64(h&0xffff) + float64(h>>16&0xffff) + float64(h>>32&0xffff) + float64(h>>48)
	return (s/65535 - 2) * math.Sqrt(3)
}
