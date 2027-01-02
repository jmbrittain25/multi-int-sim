package mti

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"math"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/jmbrittain25/multi-int-sim/internal/hifi"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi/signature"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi/world"
	"github.com/jmbrittain25/multi-int-sim/internal/wire"
)

// Fluctuation makes the echo of an entity change from look to look as real
// echoes do, beyond what its aspect alone gives: the signature model returns the
// same RCS and profile whenever the aspect is the same. Left out, it changes
// nothing, and the files are the same as without it.
//
// The draws come from a random stream of their own, so that with everything
// else the same only the physics added here changes what is detected.
type Fluctuation struct {
	// Preset fills in all settings below with a named set: harsh. Settings given
	// as well are used instead of the preset's.
	Preset string `yaml:"preset"`
	// Attitude is the rms of small turns of the whole body about each of its axes
	// from one look to the next, in degrees: a car rocking on its springs, a
	// helmsman's yaw, turbulence. Ships also roll and pitch with the sea in the
	// world itself.
	Attitude Domains `yaml:"attitude_deg"`
	// Vibration is the rms displacement of each scattering centre on its own, in
	// mm: engines, panels, the hull girder, masts and rigging, wheels.
	Vibration Domains `yaml:"vibration_mm"`
	// Flicker is the rms change of each centre's strength, in dB, with its mean
	// power kept: small parts that turn a little, mirrors, whips, doors.
	Flicker float64 `yaml:"flicker_db"`
	// Multipath adds the bounces off the ground or the sea below.
	Multipath Multipath `yaml:"multipath"`
	// Obscuration hides parts of the entity behind what stands in front of it.
	Obscuration Obscuration `yaml:"obscuration"`
	// Load changes the entity itself from time to time: cargo, covers, fittings.
	Load Load `yaml:"load"`
	// Calibration is the rms of the gain error of each satellite, dB, the same
	// for all its looks. It is not in the RCS of the detection decision, only in
	// what the files say; the stated RCS sigma includes it.
	Calibration float64 `yaml:"calibration_db"`

	resolved bool // the preset is in the settings already
}

// Domains holds a setting for entities on the ground, at sea and in the air.
type Domains struct {
	Ground   float64 `yaml:"ground"`
	Maritime float64 `yaml:"maritime"`
	Air      float64 `yaml:"air"`
}

func (d Domains) of(k wire.Kind) float64 {
	switch k {
	case wire.Maritime:
		return d.Maritime
	case wire.Air:
		return d.Air
	}
	return d.Ground
}

// Multipath is the mirror image of each part in the ground or the sea, for all
// that is not in the air: out and back by the surface, or once each way. It
// makes lobes in elevation and adds echoes further away than the entity, at the
// delay of the height. The mean power stays that of the class.
type Multipath struct {
	Enabled bool `yaml:"enabled"`
	// Rms height of paved ground, and of the ground off the road, m. The sea's
	// is a quarter of its significant wave height at the entity.
	Road    float64 `yaml:"road_roughness_m"`
	OffRoad float64 `yaml:"off_road_roughness_m"`
	// Diffuse is the rms amplitude of the incoherent bounce of a rough surface
	// over that of a smooth one.
	Diffuse float64 `yaml:"diffuse"`
}

// Obscuration is, for things on the ground, a screen that may stand between it
// and the radar in a look: a wall, a hedge, a berm, a parked car, the corner of
// a building. What lies below the line from its top to the radar is hidden, so
// that more is hidden at low grazing angles. For ships it is the crests of the
// waves in front of their low parts.
type Obscuration struct {
	Chance   float64 `yaml:"chance"`     // of a screen in one look
	Height   float64 `yaml:"height_m"`   // mean height of its top, exponential
	Distance float64 `yaml:"distance_m"` // mean gap to the entity, exponential
	Width    float64 `yaml:"width_m"`    // mean width across the line of sight, exponential
	Loss     float64 `yaml:"loss_db"`    // there and back, of what it hides
	// Waves scales the height of the crests, of Rayleigh distributed height for
	// the sea state at the ship; 0 is none.
	Waves float64 `yaml:"waves"`
}

// Load changes each entity every so often: loaded or empty, covers on or off,
// booms up or down. Each entity has its own times of change.
type Load struct {
	Every time.Duration `yaml:"every"`    // 0 means 12 h
	Level float64       `yaml:"level_db"` // rms of the change of the whole, dB
	Share float64       `yaml:"share"`    // of scattering centres that go or double
}

// presets hold named settings.
var presets = map[string]Fluctuation{
	"harsh": {
		Attitude:    Domains{Ground: 1, Maritime: 1, Air: 0.5},
		Vibration:   Domains{Ground: 1, Maritime: 2, Air: 0.5},
		Flicker:     3,
		Multipath:   Multipath{Enabled: true, Road: 0.003, OffRoad: 0.03, Diffuse: 0.2},
		Obscuration: Obscuration{Chance: 0.3, Height: 1.5, Distance: 5, Width: 6, Loss: 15, Waves: 1},
		Load:        Load{Every: 12 * time.Hour, Level: 3, Share: 0.25},
		Calibration: 1.5,
	},
}

// FluctuationPreset returns the settings of a named preset.
func FluctuationPreset(name string) (Fluctuation, error) {
	f, ok := presets[name]
	if !ok {
		return Fluctuation{}, fmt.Errorf("mti fluctuation: no preset %q; there is harsh", name)
	}
	f.Preset, f.resolved = name, true
	return f, nil
}

// UnmarshalYAML starts from the preset, if one is named, and puts what is given
// over it. Unknown settings are errors. All settings are written out when the
// block is on, zeros too, so that what a run keeps reads back the same.
func (f *Fluctuation) UnmarshalYAML(n *yaml.Node) error {
	type plain Fluctuation
	strict := func(into any) error {
		b, err := yaml.Marshal(n)
		if err != nil {
			return err
		}
		d := yaml.NewDecoder(bytes.NewReader(b))
		d.KnownFields(true)
		return d.Decode(into)
	}
	var named struct {
		Preset string `yaml:"preset"`
	}
	if err := n.Decode(&named); err != nil {
		return err
	}
	*f = Fluctuation{}
	if named.Preset != "" {
		p, err := FluctuationPreset(named.Preset)
		if err != nil {
			return err
		}
		*f = p
	}
	if err := strict((*plain)(f)); err != nil {
		return fmt.Errorf("mti fluctuation: %w", err)
	}
	f.resolved = true
	return nil
}

// MarshalYAML writes the settings that are used, with a preset named from Go
// filled in.
func (f Fluctuation) MarshalYAML() (any, error) {
	type plain Fluctuation
	if p, err := FluctuationPreset(f.Preset); err == nil && !f.resolved && !f.on() {
		f = p
	}
	return plain(f), nil
}

func (f *Fluctuation) on() bool {
	return f.Attitude != (Domains{}) || f.Vibration != (Domains{}) || f.Flicker != 0 || f.Multipath.Enabled ||
		f.Obscuration.Chance != 0 || f.Obscuration.Waves != 0 || f.Load.Level != 0 || f.Load.Share != 0 || f.Calibration != 0
}

func (f *Fluctuation) check() error {
	if f.Preset != "" && !f.resolved && !f.on() {
		// Set from Go as the name alone.
		p, err := FluctuationPreset(f.Preset)
		if err != nil {
			return err
		}
		*f = p
	} else if _, ok := presets[f.Preset]; f.Preset != "" && !ok {
		return fmt.Errorf("mti fluctuation: no preset %q; there is harsh", f.Preset)
	}
	o := &f.Obscuration
	bad := func(x float64) bool { return x < 0 || math.IsNaN(x) }
	for _, x := range []float64{f.Attitude.Ground, f.Attitude.Maritime, f.Attitude.Air, f.Vibration.Ground, f.Vibration.Maritime, f.Vibration.Air,
		f.Flicker, f.Multipath.Road, f.Multipath.OffRoad, f.Multipath.Diffuse, o.Height, o.Distance, o.Width, o.Loss, o.Waves, f.Load.Level, f.Calibration} {
		if bad(x) {
			return fmt.Errorf("mti fluctuation: settings must not be below zero")
		}
	}
	if o.Chance < 0 || o.Chance > 1 || f.Load.Share < 0 || f.Load.Share > 1 || f.Multipath.Diffuse > 1 || f.Load.Every < 0 {
		return fmt.Errorf("mti fluctuation: chance, share and diffuse lie between 0 and 1, and every is not negative")
	}
	if o.Chance > 0 && o.Height <= 0 {
		return fmt.Errorf("mti fluctuation: obscuration needs a height")
	}
	return nil
}

// fluctuation draws the variation of each look.
type fluctuation struct {
	cfg   Fluctuation
	world *world.World
	start time.Time
	key   uint64    // of this run's draws
	cal   []float64 // dB, for each satellite
}

func newFluctuation(env hifi.Env, cfg Fluctuation, sats int) (*fluctuation, error) {
	if err := cfg.check(); err != nil {
		return nil, err
	}
	if !cfg.on() {
		return nil, nil
	}
	r := env.Rand("mti fluctuation")
	f := &fluctuation{cfg: cfg, world: env.World, start: env.Start, key: r.Uint64(), cal: make([]float64, max(1, sats))}
	for i := range f.cal {
		f.cal[i] = cfg.Calibration * r.NormFloat64()
	}
	return f, nil
}

// calibration is the gain error of a satellite, dB.
func (f *fluctuation) calibration(sat int) (bias, sigma float64) {
	if f == nil || sat < 0 || sat >= len(f.cal) {
		return 0, 0
	}
	return f.cal[sat], f.cfg.Calibration
}

// draws is a small random source made from a hash.
type draws struct{ s uint64 }

func (d *draws) next() uint64 {
	d.s += 0x9e3779b97f4a7c15
	return hashMix(d.s)
}
func (d *draws) float() float64 { return float64(d.next()>>11) / (1 << 53) }
func (d *draws) normal() float64 {
	u := max(d.float(), 1e-300)
	return math.Sqrt(-2*math.Log(u)) * math.Cos(2*math.Pi*d.float())
}
func (d *draws) exp() float64 { return -math.Log(max(d.float(), 1e-300)) }

// hashMix is the finaliser of splitmix64.
func hashMix(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ x>>30) * 0xbf58476d1ce4e5b9
	x = (x ^ x>>27) * 0x94d049bb133111eb
	return x ^ x>>31
}

// vary gives the model and the look of one member of a contact as they are in
// this look. The draws depend only on the dwell and the entity, so that a look
// made again, as by the checks, draws the same.
func (f *fluctuation) vary(d *Dwell, st *world.State, model *signature.Model, look signature.Look) (*signature.Model, signature.Look) {
	if f == nil {
		return model, look
	}
	c := &f.cfg
	e := &f.world.Entities()[st.Num]
	h := fnv.New64a()
	h.Write([]byte(d.ID))
	r := draws{hashMix(f.key ^ h.Sum64() ^ uint64(st.Num+1)*0xd1b54a32d192ed03)}
	v := &signature.Variation{Seed: r.next()}
	lambda := lightSpeed / look.Frequency

	// The surface in body axes, from the pitch and roll that the world gives.
	sp, cp := math.Sincos(st.Pitch)
	sr, cr := math.Sincos(st.Roll)
	n := [3]float64{sp, -sr * cp, cp * cr}
	u := lookUnit(look)
	if s := c.Attitude.of(st.Domain) * math.Pi / 180; s > 0 {
		// A small turn of the body: what is fixed outside it turns the other way.
		w := [3]float64{s * r.normal(), s * r.normal(), s * r.normal()}
		u, n = turn(u, w), turn(n, w)
		look.Az = math.Atan2(u[1], u[0]) / math.Pi * 180
		look.El = math.Asin(max(-1, min(1, u[2]))) / math.Pi * 180
	}
	v.Up = n
	v.Jitter = 4 * math.Pi * c.Vibration.of(st.Domain) / 1000 / lambda
	v.Flicker = c.Flicker * math.Ln10 / 20

	surface := st.Domain != wire.Air
	sea := st.Domain == wire.Maritime
	hs := 0.0
	if sea {
		hs = waveHeight(f.world.Weather(st.Lon, st.Lat, d.Mid).SeaState)
		switch st.Phase { // as the world has it: sheltered in harbour
		case "berthed", "manoeuvring", "moored":
			hs *= 0.1
		case "anchored":
			hs *= 0.5
		}
	}
	if m := &c.Multipath; m.Enabled && surface {
		rough := m.Road
		switch {
		case sea:
			rough = hs / 4
		case st.Phase == "off_road" || st.Phase == "ramp":
			rough = m.OffRoad
		}
		v.Surface = &signature.Surface{Sea: sea, Roughness: rough, Diffuse: m.Diffuse}
	}
	// How far the entity reaches towards the radar and across the line of sight.
	sa, ca := math.Sincos(look.Az * math.Pi / 180)
	near := (math.Abs(ca)*e.Length + math.Abs(sa)*e.Width) / 2
	across := (math.Abs(sa)*e.Length + math.Abs(ca)*e.Width) / 2
	o := &c.Obscuration
	switch {
	case !surface:
	case sea && o.Waves > 0 && hs > 0:
		// The crests of a sea of significant height hs stand Rayleigh distributed
		// about a quarter of it high; the waves are about 39 hs long, those of a
		// fully developed sea (Pierson and Moskowitz 1964).
		v.Waves = &signature.Waves{Crest: o.Waves * hs / 4, Reach: 39 * hs / 2, Pass: math.Pow(10, -40.0/40)}
	case !sea && o.Chance > 0 && r.float() < o.Chance:
		mid := across * (2*r.float() - 1)
		half := o.Width * r.exp() / 2
		v.Screen = &signature.Screen{Distance: near + o.Distance*r.exp(), Top: o.Height * r.exp(),
			From: mid - half, To: mid + half, Pass: math.Pow(10, -o.Loss/40)}
	}
	if l := &c.Load; l.Level != 0 || l.Share != 0 {
		every := l.Every.Hours()
		if every == 0 {
			every = 12
		}
		k := hashMix(f.key + uint64(st.Num)*0x9e3779b97f4a7c15)
		epoch := math.Floor(d.Mid.Sub(f.start).Hours()/every + float64(k>>11)/(1<<53))
		lr := draws{hashMix(k ^ uint64(int64(epoch))*0xd1b54a32d192ed03)}
		v.Level = math.Pow(10, l.Level*lr.normal()/10)
		v.Load, v.Changed = lr.next()|1, l.Share
	}
	return model.With(v), look
}

func lookUnit(l signature.Look) [3]float64 {
	x, y, z := l.Unit()
	return [3]float64{x, y, z}
}

// turn rotates a vector by minus the small rotation w (radians about x, y and z),
// by Rodrigues' formula.
func turn(a, w [3]float64) [3]float64 {
	t := math.Sqrt(w[0]*w[0] + w[1]*w[1] + w[2]*w[2])
	if t == 0 {
		return a
	}
	k := [3]float64{-w[0] / t, -w[1] / t, -w[2] / t}
	s, c := math.Sincos(t)
	kxa := [3]float64{k[1]*a[2] - k[2]*a[1], k[2]*a[0] - k[0]*a[2], k[0]*a[1] - k[1]*a[0]}
	ka := k[0]*a[0] + k[1]*a[1] + k[2]*a[2]
	var o [3]float64
	for i := range o {
		o[i] = a[i]*c + kxa[i]*s + k[i]*ka*(1-c)
	}
	return o
}

// waveHeight is the significant height of waves for a sea state, m, on the
// Douglas scale as the world has it.
func waveHeight(state float64) float64 {
	lim := [...]float64{0, 0, 0.1, 0.5, 1.25, 2.5, 4, 6, 9, 14}
	state = max(0, state)
	i := min(8, int(state))
	return lim[i] + (lim[i+1]-lim[i])*(state-float64(i))
}
