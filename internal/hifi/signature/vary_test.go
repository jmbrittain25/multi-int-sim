package signature

import (
	"encoding/binary"
	"hash/fnv"
	"math"
	"math/cmplx"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/jmbrittain25/multi-int-sim/internal/class"
)

// What the package gave before variations were added, for 1,560 looks at all
// classes. Change it only when the model is changed on purpose.
const before = 0xd6033933c4f20fc8

func TestModelIsAsBefore(t *testing.T) {
	sum := func(vary bool) uint64 {
		h := fnv.New64a()
		r := rand.New(rand.NewPCG(11, 12))
		var b []byte
		for _, c := range class.All {
			for v := range uint64(3) {
				m := For(c.ID, v)
				if vary {
					m = m.With(&Variation{}) // nothing varies
				}
				for range 20 {
					l := Look{Az: 360 * r.Float64(), El: -10 + 80*r.Float64(), Frequency: 9.8e9, Bandwidth: []float64{0, 150e6, 600e6}[r.IntN(3)], Pol: []string{"HH", "VV", "HV"}[r.IntN(3)]}
					rcs, p := m.Measure(l, []string{"rect", "taylor35"}[r.IntN(2)])
					b = binary.LittleEndian.AppendUint64(b[:0], math.Float64bits(rcs))
					b = binary.LittleEndian.AppendUint64(b, math.Float64bits(m.RCS(l)))
					b = binary.LittleEndian.AppendUint64(b, math.Float64bits(p.Ref))
					for _, x := range p.Sigma {
						b = binary.LittleEndian.AppendUint64(b, math.Float64bits(x))
					}
					h.Write(b)
				}
			}
		}
		return h.Sum64()
	}
	if got := sum(false); got != before {
		t.Errorf("the model gives %016x, not %016x as before", got, uint64(before))
	}
	if got := sum(true); got != before {
		t.Errorf("an empty variation gives %016x, not %016x", got, uint64(before))
	}
}

func harsh(seed uint64) *Variation {
	return &Variation{Seed: seed, Level: 1.3, Jitter: 0.8, Flicker: 0.35, Changed: 0.25, Load: 99,
		Surface: &Surface{Roughness: 0.003, Diffuse: 0.2}, Screen: &Screen{Distance: 4, Top: 1, From: -1, To: 3, Pass: 0.2}}
}

// One look gives one RCS and one profile, whichever is asked for first.
func TestVariationIsRepeatable(t *testing.T) {
	for _, id := range []string{"car", "fishing_boat", "airliner"} {
		l := Look{37, 30, 9.8e9, 150e6, "HH"}
		a, b := For(id, 5).With(harsh(7)), For(id, 5).With(harsh(7))
		rcs, p := a.Measure(l, "taylor35")
		if b.RCS(l) != rcs || !slices.Equal(b.Profile(l, "taylor35").Sigma, p.Sigma) {
			t.Errorf("%s: one variation gives two echoes", id)
		}
		if For(id, 5).With(harsh(8)).RCS(l) == rcs {
			t.Errorf("%s: two looks give the same RCS", id)
		}
	}
}

// A point above smooth ground lobes in elevation as the two bounces and the
// mirror image make it: |1 + Γ exp(-j 4π f h sin ψ / c)|⁴, with the mean kept.
func TestMultipathLobes(t *testing.T) {
	const h, f = 1.5, 9.8e9
	m := point(dot(0, 0, h, 1)).With(&Variation{Surface: &Surface{}})
	worst := 0.0
	for el := 5.0; el < 70; el += 0.01 {
		s := math.Sin(el * deg)
		root := cmplx.Sqrt(5 - 0.2i - complex(1-s*s, 0))
		g := (complex(s, 0) - root) / (complex(s, 0) + root)
		a := cmplx.Abs(1 + g*cmplx.Exp(complex(0, -4*math.Pi*f*h*s/c0)))
		n := cmplx.Abs(g) * cmplx.Abs(g)
		want := a * a * a * a / (1 + 4*n + n*n)
		worst = max(worst, math.Abs(m.RCS(Look{0, el, f, 0, "HH"})-want))
	}
	// The point of the test's ellipsoid moves by a nanometre with the look.
	if worst > 1e-6 {
		t.Errorf("lobes differ from the formula by %.2g m²", worst)
	}
	// In the profile the bounces lie further away, by the height times sin ψ,
	// with 4|Γ|² and |Γ|⁴ of the power.
	l := Look{0, 30, f, 600e6, "HH"}
	p := m.Profile(l, "taylor35")
	bin := func(near float64) float64 { return p.Sigma[int(math.Round(p.Ref-near/p.Bin))] }
	root := cmplx.Sqrt(5 - 0.2i - 0.75)
	g := cmplx.Abs((0.5 - root) / (0.5 + root))
	if d, b, i := bin(h/2), bin(0), bin(-h/2); math.Abs(b/d/(4*g*g)-1) > 0.25 || math.Abs(i/d/(g*g*g*g)-1) > 0.25 {
		t.Errorf("point, bounce and mirror image: %.3g, %.3g, %.3g m²; |Γ| = %.2f", d, b, i, g)
	}
}

// A screen hides what is below the line from its top to the radar.
func TestScreenHides(t *testing.T) {
	m := point(dot(0, 0, 0.5, 1)).With(&Variation{Screen: &Screen{Distance: 5, Top: 1.5, From: -10, To: 10, Pass: 0.1}})
	if s := m.RCS(Look{0, 5, 9.8e9, 0, "HH"}); math.Abs(s/1e-4-1) > 1e-9 {
		t.Errorf("hidden at 5°: %v m², not 1e-4", s)
	}
	if s := m.RCS(Look{0, 30, 9.8e9, 0, "HH"}); math.Abs(s-1) > 1e-9 {
		t.Errorf("seen over it at 30°: %v m²", s)
	}
	front := point(dot(-6, 0, 0.5, 1)).With(m.vary) // between the screen and the radar
	if s := front.RCS(Look{180, 5, 9.8e9, 0, "HH"}); math.Abs(s-1) > 1e-9 {
		t.Errorf("a screen behind it hides it: %v m²", s)
	}
}

// A change of load scales everything; parts that change are chosen by the load.
func TestLoad(t *testing.T) {
	l := Look{120, 25, 9.8e9, 300e6, "HH"}
	m := For("tractor_trailer", 2)
	if a, b := m.RCS(l), m.With(&Variation{Level: 2}).RCS(l); math.Abs(b/a-2) > 1e-9 {
		t.Errorf("twice the power gives %.4f times the RCS", b/a)
	}
	a, b := m.With(&Variation{Changed: 0.3, Load: 5}), m.With(&Variation{Changed: 0.3, Load: 5, Seed: 77})
	if a.RCS(l) != b.RCS(l) || a.RCS(l) == m.With(&Variation{Changed: 0.3, Load: 6}).RCS(l) {
		t.Error("the parts that change do not follow the load")
	}
}

// With phases at random the RCS of many parts is exponential, and flicker keeps
// the mean power.
func TestJitterAndFlicker(t *testing.T) {
	m := For("car", 3)
	l := Look{63, 35, 9.8e9, 0, "HH"}
	stats := func(v Variation) (mean, spread float64) {
		var x []float64
		for k := range uint64(3000) {
			v.Seed = k
			x = append(x, m.With(&v).RCS(l))
		}
		for _, s := range x {
			mean += s / float64(len(x))
		}
		for _, s := range x {
			spread += (s - mean) * (s - mean) / float64(len(x))
		}
		return mean, math.Sqrt(spread) / mean
	}
	a, q := stats(Variation{Jitter: 20})
	if q < 0.85 || q > 1.15 {
		t.Errorf("random phases: deviation over mean %.2f", q)
	}
	if b, _ := stats(Variation{Jitter: 20, Flicker: 0.7}); math.Abs(b/a-1) > 0.08 {
		t.Errorf("flicker turns the mean power by %.3f", b/a)
	}
	if _, q := stats(Variation{Jitter: 0.05}); q > 0.2 {
		t.Errorf("small jitter: deviation over mean %.2f", q)
	}
}

// The mirror images lie within the profile, and it holds the RCS as before.
func TestImagesStayInTheProfile(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, c := range class.All {
		m := For(c.ID, 3)
		for k := range 5 {
			l := Look{360 * r.Float64(), 5 + 60*r.Float64(), 9.6e9, 150e6, "HH"}
			v := harsh(uint64(k))
			v.Surface.Sea = k%2 == 0
			rcs, p := m.With(v).Measure(l, "rect")
			sum := 0.0
			for _, s := range p.Sigma {
				sum += s
			}
			if q := sum / p.Spread / rcs; q < 0.9 || q > 1.001 {
				t.Errorf("%s at %.0f/%.0f: profile holds %.3f of the RCS", c.ID, l.Az, l.El, q)
			}
		}
	}
}

func BenchmarkMeasureVaried(b *testing.B) {
	for _, id := range []string{"container_ship", "tanker", "frigate", "airliner", "car"} {
		m := For(id, 1)
		b.Run(id, func(b *testing.B) {
			b.ReportAllocs()
			for i := range b.N {
				v := harsh(uint64(i))
				if id == "airliner" {
					v.Surface, v.Screen = nil, nil
				}
				m.With(v).Measure(Look{float64(i%360) + 0.3, 30, 9.6e9, 150e6, "HH"}, "taylor35")
			}
		})
	}
}
