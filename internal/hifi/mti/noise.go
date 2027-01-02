package mti

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"

	"github.com/jmbrittain25/multi-int-sim/internal/geo"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi/world"
)

// Kinds of noise, as truth/links names them. A detection of noise has no
// entities, and its note starts with its kind. One that comes from a place that
// stays the same all run adds the place: "land_clutter spot:L1234.5".
const (
	kindThermal  = "false_alarm"      // receiver noise over the threshold
	kindSea      = "sea_spike"        // a breaking wave
	kindCoast    = "coast_clutter"    // surf and the edge of land and sea, which the filter does not cancel
	kindLand     = "land_clutter"     // trees and brush in the wind, and bright spots that leak
	kindRain     = "rain_clutter"     // rain that the wind carries, filling the beam
	kindTurbine  = "wind_turbine"     // turning blades
	kindDiscrete = "clutter_discrete" // a few bright points that look like a small target
)

// noiseKinds are those that the settings mix; clutter_discrete is a share of the
// clutter of sea, coast and land instead.
var noiseKinds = [...]string{kindThermal, kindSea, kindCoast, kindLand, kindRain, kindTurbine}

// noiseModes says in which of ground, maritime and air each kind is seen. The
// ground mode leaves open water to the maritime one and the other way round,
// and the air mode's speeds are beyond what the surface does except blades.
var noiseModes = [len(noiseKinds)][3]bool{
	{true, true, true},   // thermal
	{false, true, false}, // sea spikes
	{true, true, false},  // coast
	{true, false, false}, // land
	{true, true, false},  // rain
	{true, false, true},  // wind turbines
}

// brightness is the mean of the exponential excess over the threshold, in units
// of the threshold: clutter that passes tends to pass by more than noise.
var brightness = [len(noiseKinds)]float64{0, 0.8, 1.5, 0.6, 0.8, 3}

// Noise makes the radar report things that are not there, at a rate that is
// set as a ratio to what is. It changes nothing while Ratio is 0: then only the
// radar's own false alarms of its threshold and of breaking waves remain, about
// one file in twenty.
type Noise struct {
	// Ratio is how many files of noise each mode delivers for each true
	// detection, over the run: 0.1 is a quiet radar, 10 one where only one file
	// in eleven is a target. The radar's own false alarms count towards it.
	Ratio float64 `yaml:"ratio"`
	// Mix weighs the kinds where their conditions are typical: sea state 3 for
	// sea spikes, a coast that crosses the cell for coast clutter, wind of 5 m/s
	// over flat land for land clutter, 2 mm/h of rain, fifteen turbines that turn.
	// Rougher sea, longer coasts, more wind and relief, heavier rain and more
	// turbines give more of their kind.
	Mix map[string]float64 `yaml:"mix,omitempty"`
	// Lookalike is the share of the clutter of sea, coast and land that is built
	// like a small target: two to five bright points over some metres.
	Lookalike float64 `yaml:"lookalike"`
	// Fixed is the share of coast and land clutter that comes from a few places
	// of each cell that stay the same all run. Wind turbines always do.
	Fixed float64 `yaml:"fixed_share"`
	// Farms is the chance that a cell with land has a wind farm.
	Farms float64 `yaml:"wind_farms"`
}

func noiseDefaults() Noise {
	return Noise{
		Mix:       map[string]float64{kindThermal: 1, kindSea: 1, kindCoast: 0.5, kindLand: 1, kindRain: 0.5, kindTurbine: 0.5},
		Lookalike: 0.05, Fixed: 0.3, Farms: 0.08,
	}
}

func (n *Noise) check() error {
	if n.Ratio < 0 || n.Ratio > 100 {
		return fmt.Errorf("noise ratio %g: must be from 0 to 100", n.Ratio)
	}
	if n.Lookalike < 0 || n.Lookalike > 1 || n.Fixed < 0 || n.Fixed > 1 || n.Farms < 0 || n.Farms > 1 {
		return fmt.Errorf("noise lookalike, fixed_share and wind_farms are shares from 0 to 1")
	}
	known := map[string]bool{}
	for _, k := range noiseKinds {
		known[k] = true
	}
	for k, v := range n.Mix {
		if !known[k] {
			return fmt.Errorf("noise mix: no kind %q (there are %v)", k, noiseKinds)
		}
		if v < 0 {
			return fmt.Errorf("noise mix: %s cannot weigh less than nothing", k)
		}
	}
	return nil
}

// noisePrior is what a dwell of each mode holds in a run with the default
// settings, from the first six hours of seed 1: true detections, the radar's own
// false alarms that pass the test of elevation, the sum of the weights of the
// kinds and the share of drawn noise that is made. It stands for the run until
// the run itself has said enough.
var noisePrior = [3]struct{ real, own, weight, made float64 }{
	{0.66, 0.0048, 3.3, 0.75},
	{0.84, 0.0025, 3.4, 0.83},
	{0.050, 0.0174, 1.02, 0.93},
}

// priorDwells is how many dwells the prior counts as.
const priorDwells = 300

// tally keeps what one mode has delivered so far.
type tally struct {
	dwells, real, own, weight, tried, made float64
	kept                                   float64 // of own, after thinning
}

// spot is a place of clutter that stays where it is.
type spot struct {
	lon, lat float64
	east     float64 // unit vector towards the sea, for the shore
	north    float64
	id       string
	seed     uint64
}

// cellGeo is what noise needs to know of a cell. It is found on first use.
type cellGeo struct {
	shore    []spot // points on the shore, about 700 m apart along the grid
	shoreKm  float64
	sea      [2]float64 // a place at sea, for its weather
	wet      bool       // whether there is any
	fixed    [2][]spot  // of the shore and of the land
	turbines []spot
}

func (s *System) geoOf(num int) *cellGeo {
	if g := s.geo[num]; g != nil {
		return g
	}
	c := &s.cells[num]
	r := rand.New(rand.NewPCG(s.noiseSeed, uint64(num)))
	g := &cellGeo{}
	const n = 48
	half := 0.65 * c.size // the footprint is a little larger than the cell
	step := 2 * half / n
	at := func(i, j int) (lon, lat float64) {
		return geo.Step(c.lon, c.lat, -half+(float64(i)+0.5)*step, -half+(float64(j)+0.5)*step)
	}
	var water [n][n]bool
	var dry [][2]float64
	best := math.Inf(1)
	for i := range n {
		for j := range n {
			lon, lat := at(i, j)
			water[i][j] = world.IsWater(lon, lat)
			if !water[i][j] {
				dry = append(dry, [2]float64{lon, lat})
			} else if d := float64((i-n/2)*(i-n/2) + (j-n/2)*(j-n/2)); d < best {
				best, g.sea, g.wet = d, [2]float64{lon, lat}, true
			}
		}
	}
	// The shore crosses the grid between points of land and of water. Each
	// crossing is found to a few metres; a curve of length L crosses a square
	// grid of spacing h about 4L/(πh) times.
	crossings := 0
	for i := range n {
		for j := range n {
			for _, o := range [2][2]int{{1, 0}, {0, 1}} {
				a, b := [2]int{i, j}, [2]int{i + o[0], j + o[1]}
				if b[0] >= n || b[1] >= n || water[a[0]][a[1]] == water[b[0]][b[1]] {
					continue
				}
				crossings++
				wlon, wlat := at(a[0], a[1])
				dlon, dlat := at(b[0], b[1])
				if !water[a[0]][a[1]] {
					wlon, wlat, dlon, dlat = dlon, dlat, wlon, wlat
				}
				lo, hi := 0.0, 1.0 // from the water to the land
				for range 8 {
					mid := (lo + hi) / 2
					if world.IsWater(wlon+(dlon-wlon)*mid, wlat+(dlat-wlat)*mid) {
						lo = mid
					} else {
						hi = mid
					}
				}
				f := (lo + hi) / 2
				e, no := geo.Offset(dlon, dlat, wlon, wlat)
				k := math.Hypot(e, no)
				g.shore = append(g.shore, spot{lon: wlon + (dlon-wlon)*f, lat: wlat + (dlat-wlat)*f, east: e / k, north: no / k})
			}
		}
	}
	g.shoreKm = math.Pi * step / 1000 * float64(crossings) / 4
	pick := func(from int, kind byte, list *[]spot, lonlat func(int) (float64, float64, float64, float64)) {
		if from == 0 {
			return
		}
		for i := range min(8, from) {
			k := r.IntN(from)
			lon, lat, e, no := lonlat(k)
			*list = append(*list, spot{lon: lon, lat: lat, east: e, north: no, id: string(kind) + strconv.Itoa(num) + "." + strconv.Itoa(i), seed: r.Uint64() | 1})
		}
	}
	pick(len(g.shore), 'C', &g.fixed[0], func(k int) (float64, float64, float64, float64) {
		return g.shore[k].lon, g.shore[k].lat, g.shore[k].east, g.shore[k].north
	})
	pick(len(dry), 'L', &g.fixed[1], func(k int) (float64, float64, float64, float64) { return dry[k][0], dry[k][1], 0, 0 })
	// A wind farm: rows of turbines some 450 m apart, on land.
	if len(dry) > n*n/5 && r.Float64() < s.cfg.Noise.Farms {
		mid := dry[r.IntN(len(dry))]
		turn := r.Float64() * math.Pi
		st, ct := math.Sincos(turn)
		count := 8 + r.IntN(18)
		for i := range count {
			x, y := float64(i%5-2)*450, float64(i/5-2)*450
			lon, lat := geo.Step(mid[0], mid[1], x*ct-y*st, x*st+y*ct)
			if world.IsWater(lon, lat) {
				continue
			}
			g.turbines = append(g.turbines, spot{lon: lon, lat: lat, id: "T" + strconv.Itoa(num) + "." + strconv.Itoa(i), seed: r.Uint64() | 1})
		}
	}
	s.geo[num] = g
	return g
}

// noiseWeights says how likely each kind is in a dwell, before the ratio.
func (s *System) noiseWeights(d *Dwell) (w [len(noiseKinds)]float64) {
	c := &s.cells[d.cellNum]
	g := s.geoOf(d.cellNum)
	sea := d.seaState
	if g.wet && c.land > 0.5 {
		sea = s.env.World.Weather(g.sea[0], g.sea[1], d.Mid).SeaState
	}
	for i, kind := range noiseKinds {
		if !noiseModes[i][d.Mode] {
			continue
		}
		var x float64
		switch kind {
		case kindThermal:
			x = 1
		case kindSea:
			// Spikes stand out at low grazing angles, where the sea is spiky
			// (K shape 0.6 at 20 degrees, 11 at 45: Rosenberg and Bocquet 2015).
			x = (1 - c.land) * math.Pow((sea+0.5)/3.5, 3) * max(0.25, min(3, math.Pow(30/max(d.Grazing, 5), 2)))
		case kindCoast:
			x = g.shoreKm / (c.size / 1000) * (1 + sea) / 4
		case kindLand:
			x = c.land * (0.4 + 0.12*d.wind) * (1 + c.relief/300)
		case kindRain:
			if d.rain > 0.1 {
				x = math.Pow(d.rain/2, 0.7)
			}
		case kindTurbine:
			x = float64(len(g.turbines)) / 15
			if d.wind < 3 {
				x *= 0.05 // idling
			}
		}
		w[i] = x * s.cfg.Noise.Mix[kind]
	}
	return w
}

// addNoise makes the noise of one dwell, beyond the radar's own, so that the
// ratio to true detections holds over the run. real and own are what the dwell
// holds already. keep is the share of the radar's own false alarms to deliver:
// below 1 when they alone would be more than the ratio.
func (s *System) addNoise(d *Dwell, mode *Mode, real, own int) (out []*measured, keep float64) {
	t, p := &s.tally[d.Mode], &noisePrior[d.Mode]
	w := s.noiseWeights(d)
	sum := 0.0
	for _, x := range w {
		sum += x
	}
	t.dwells++
	t.real += float64(real)
	t.own += float64(own)
	t.weight += sum
	wanted := s.cfg.Noise.Ratio * (t.real + priorDwells*p.real)
	has := t.own + priorDwells*p.own
	keep = 1
	if has > wanted {
		keep = wanted / has
	}
	k := max(0, wanted-keep*has) / (t.weight + priorDwells*p.weight) * (t.tried + priorDwells) / (t.made + priorDwells*p.made)
	// The averages so far lag when traffic grows or falls in the course of a
	// day, so what the run still owes, or has made too much of, is paid back
	// over the next dwells.
	owed := s.cfg.Noise.Ratio*t.real - t.kept - t.made
	pay := max(0.25, min(4, 1+owed/max(20, 0.05*s.cfg.Noise.Ratio*t.real)))
	k *= pay
	if keep < 1 { // all from the radar's own: keep more or fewer of them
		keep = min(1, keep*pay)
	}
	for i, kind := range noiseKinds {
		for range poissonAny(s.nrnd, k*w[i]) {
			t.tried++
			if m := s.noiseEvent(d, mode, i, kind); m != nil {
				t.made++
				out = append(out, m)
			}
		}
	}
	return out, keep
}

// noiseEvent makes one detection of noise, or nothing if what was drawn lies
// outside the beam or hidden, or moves too slowly or too fast for the mode.
func (s *System) noiseEvent(d *Dwell, mode *Mode, i int, kind string) *measured {
	r, nz := s.nrnd, &s.cfg.Noise
	c := &s.cells[d.cellNum]
	g := s.geoOf(d.cellNum)
	var sp *spot
	var p geo.Vec3
	ok := false
	at := func(lon, lat, alt float64) {
		p, ok = geo.ToECEF(lon, lat, world.Height(lon, lat)+alt), true
	}
	switch kind {
	case kindThermal, kindRain:
		alt := c.alt
		if d.Mode == air {
			alt += airNoiseHeight * r.Float64()
		}
		p, ok = s.inBeam(d, r, alt, nil)
	case kindSea:
		p, ok = s.inBeam(d, r, c.alt, func(lon, lat float64) bool { return world.IsWater(lon, lat) })
		if ok {
			lon, lat := lonLat(p)
			at(lon, lat, 0)
		}
	case kindCoast:
		if len(g.fixed[0]) > 0 && r.Float64() < nz.Fixed {
			sp = &g.fixed[0][r.IntN(len(g.fixed[0]))]
		} else if len(g.shore) > 0 {
			sp = &g.shore[r.IntN(len(g.shore))]
		}
		if sp != nil {
			// Surf breaks on the water side, some tens to hundreds of metres out.
			out, along := 20+r.ExpFloat64()*120, r.NormFloat64()*60
			if sp.id != "" {
				out, along = 30+r.NormFloat64()*15, r.NormFloat64()*15
			}
			lon, lat := geo.Step(sp.lon, sp.lat, out*sp.east-along*sp.north, out*sp.north+along*sp.east)
			at(lon, lat, 0)
		}
		if sp != nil && sp.id == "" {
			sp = nil
		}
	case kindLand:
		if len(g.fixed[1]) > 0 && r.Float64() < nz.Fixed {
			sp = &g.fixed[1][r.IntN(len(g.fixed[1]))]
			lon, lat := geo.Step(sp.lon, sp.lat, r.NormFloat64()*15, r.NormFloat64()*15)
			at(lon, lat, 0)
		} else {
			p, ok = s.inBeam(d, r, c.alt, func(lon, lat float64) bool { return !world.IsWater(lon, lat) })
			if ok {
				lon, lat := lonLat(p)
				at(lon, lat, 0)
			}
		}
	case kindTurbine:
		if len(g.turbines) > 0 {
			sp = &g.turbines[r.IntN(len(g.turbines))]
			at(sp.lon, sp.lat, 60+40*r.Float64()) // on the blades, between hub and tip
		}
	}
	if !ok {
		return nil
	}
	dist, u, w := d.truth.look(p)
	du, dw := u-d.u, w-d.w
	if math.Abs(du) >= d.uHalf || math.Abs(dw) >= d.wHalf || !world.Visible(p, d.truth.pos) {
		return nil
	}
	x := contact{u: u, w: w, dist: dist, rate: s.noiseRate(d, mode, kind, p), gain: d.gain * d.beamLoss(du, dw) * math.Pow(d.dist/dist, 4), kept: 1}
	looks := s.looks[d.Mode]
	var power float64
	flash := kind == kindTurbine && r.Float64() < 0.15
	if kind == kindThermal {
		power = receivedNoise(r, looks, s.limits[d.Mode])
	} else {
		power = s.limits[d.Mode] * (1 + brightness[i]*r.ExpFloat64())
	}
	if flash { // a blade square to the line of sight: some 15 dB over the rest
		power = s.limits[d.Mode] + 30*(power-s.limits[d.Mode]+float64(looks))
	}
	x.energy = power - float64(looks)
	x.angle = x.energy
	m := s.measureWith(r, d, mode, &x, power)
	if v := math.Abs(m.rate); v < mode.MinSpeed || v > mode.MaxSpeed || s.gated(r, d, above(p), x.slack, m.rate) {
		return nil
	}
	m.note, m.added = kind, true
	shape := kind
	if (kind == kindSea || kind == kindCoast || kind == kindLand) && r.Float64() < nz.Lookalike {
		shape = kindDiscrete
		m.note = kindDiscrete
	}
	if kind != kindThermal {
		m.noise = &noiseShape{kind: shape, flash: flash}
		if sp != nil {
			m.noise.seed = sp.seed
		}
	}
	if sp != nil {
		m.note += " spot:" + sp.id
	}
	return m
}

// inBeam draws a place on the surface within the beam, up to a few times until
// it is of the kind asked for.
func (s *System) inBeam(d *Dwell, r *rand.Rand, alt float64, want func(lon, lat float64) bool) (geo.Vec3, bool) {
	for range 6 {
		u, w := d.u+(2*r.Float64()-1)*d.uHalf, d.w+(2*r.Float64()-1)*d.wHalf
		p, ok := onSurface(&d.truth, u, w, alt)
		if !ok {
			continue
		}
		if want == nil || want(lonLat(p)) {
			return p, true
		}
	}
	return geo.Vec3{}, false
}

// noiseRate draws the range rate of noise, in m/s: what clutter does with its
// own motion, held to what the mode reports.
func (s *System) noiseRate(d *Dwell, mode *Mode, kind string, p geo.Vec3) float64 {
	r := s.nrnd
	sign := 1.0
	if r.IntN(2) == 0 {
		sign = -1
	}
	least := mode.MinSpeed
	switch kind {
	case kindThermal:
		return (2*r.Float64() - 1) * mode.MaxSpeed
	case kindSea:
		// Breaking crests move downwind at some 2 to 3.5 m/s, about 0.8 of the
		// speed of the waves, with a spread of about 1 m/s (Rosenberg 2012, DSTO-TR-2820).
		lon, lat, _ := geo.FromECEF(p)
		axes := geo.ENU(lon, lat)
		w := s.env.World.Weather(lon, lat, d.Mid)
		speed := math.Hypot(w.WindE, w.WindN)
		e, n := w.WindE/max(speed, 1e-9), w.WindN/max(speed, 1e-9)
		if speed < 1 { // no wind to speak of: any way
			a := 2 * math.Pi * r.Float64()
			n, e = math.Sincos(a)
		}
		crest := 1.5 + 0.2*speed + r.NormFloat64()
		v := geo.Vec3(axes[0]).Scale(e * crest).Add(geo.Vec3(axes[1]).Scale(n * crest))
		return v.Dot(unit(p.Sub(d.truth.pos))) + 0.3*r.NormFloat64()
	case kindCoast:
		return sign * (least + r.ExpFloat64()*1.5)
	case kindLand:
		// Branches in the wind: Billingsley's spectrum falls by some 25 dB for
		// each m/s, so hardly anything leaks beyond 2.5 m/s.
		v := least + r.ExpFloat64()*(0.3+0.08*d.wind)
		for v > 2.5 && v > least+0.2 {
			v = least + r.ExpFloat64()*(0.3+0.08*d.wind)
		}
		return sign * v
	case kindRain:
		// Carried by the wind and falling at about 6 m/s.
		lon, lat, _ := geo.FromECEF(p)
		axes := geo.ENU(lon, lat)
		w := s.env.World.Weather(lon, lat, d.Mid)
		v := geo.Vec3(axes[0]).Scale(w.WindE).Add(geo.Vec3(axes[1]).Scale(w.WindN)).Sub(geo.Vec3(axes[2]).Scale(6))
		sight := unit(p.Sub(d.truth.pos))
		rate := v.Dot(sight) + 3*r.NormFloat64() // drops fall at different speeds
		if math.Abs(rate) < least {
			rate = math.Copysign(least+r.ExpFloat64()*0.5, rate)
		}
		return rate
	case kindTurbine:
		// Blades reach 80 to 90 m/s at the tips; the ground mode sees the slower
		// parts nearer the hub, the air mode the faster ones.
		if d.Mode == air {
			return sign * (max(least, 45) + r.Float64()*(90-max(least, 45)))
		}
		return sign * (least + r.Float64()*(mode.MaxSpeed-least))
	}
	return 0
}

// poissonAny draws a count of any mean.
func poissonAny(r *rand.Rand, mean float64) int {
	if mean < 30 {
		return poisson(r, mean)
	}
	return max(0, int(math.Round(mean+math.Sqrt(mean)*r.NormFloat64())))
}

// noiseShape says how a detection of noise looks in range.
type noiseShape struct {
	kind  string
	seed  uint64 // of a place that stays; 0 for one drawn afresh
	flash bool   // of a blade square to the line of sight
}

// point is a bright point of noise: where, in bins, and how strong against the others.
type point struct{ at, sigma float64 }

// draw makes the shape: bright points that hold their phase through the dwell,
// and clutter spread over bins that changes from one interval to the next. form
// decides the shape, speckle the phases.
func (n *noiseShape) draw(form, speckle *rand.Rand, bin float64, mode int) (pts []point, spread []float64, span float64) {
	m := func(metres float64) float64 { return metres / bin }
	between := func(lo, hi float64) float64 { return lo + (hi-lo)*form.Float64() }
	switch n.kind {
	case kindSea:
		// A crest some metres long in range: one to five bins of the maritime mode.
		pts = append(pts, point{0, 1})
		for range form.IntN(3) {
			pts = append(pts, point{m(between(0.5, 4)), between(0.2, 0.7)})
		}
	case kindTurbine:
		if n.flash {
			// A blade flashes when it lies square to the line of sight: it fills
			// its length in range for a moment.
			long := int(math.Max(2, m(between(10, 40))))
			for k := range long {
				pts = append(pts, point{float64(k), 1 / float64(long) * (0.5 + speckle.Float64())})
			}
		} else {
			pts = append(pts, point{0, 1})
			if speckle.Float64() < 0.3 {
				pts = append(pts, point{m(speckle.Float64()), between(0.1, 0.5)})
			}
		}
	case kindDiscrete:
		long := between(3, 15)
		if mode == maritime {
			long = between(8, 40)
		}
		pts = append(pts, point{0, 1.5})
		for range 1 + form.IntN(4) {
			pts = append(pts, point{m(long * form.Float64()), form.ExpFloat64()})
		}
	case kindCoast:
		long := between(15, 100)
		if mode == maritime {
			long = between(40, 250)
		}
		nb := int(math.Max(8, m(long)))
		spread = make([]float64, nb)
		var a, f, ph [3]float64
		for j := range 3 {
			a[j], f[j], ph[j] = between(0.1, 0.25), float64(j+1)*between(0.7, 1.3), between(0, 2*math.Pi)
		}
		step, drop := -1, 1.0
		if form.IntN(2) == 0 { // brighter on one side of the edge
			step, drop = int(between(0.2, 0.8)*float64(nb)), between(0.3, 0.7)
		}
		ramp := max(1, nb/25)
		for k := range spread {
			v := 1.0
			for j := range 3 {
				v += a[j] * math.Sin(2*math.Pi*f[j]*float64(k)/float64(nb)+ph[j])
			}
			if step >= 0 && k > step {
				v *= drop
			}
			v *= min(1, float64(min(k+1, nb-k))/float64(ramp))
			spread[k] = max(0.15, v)
		}
	case kindLand:
		long := between(10, 60)
		nb := int(math.Max(8, m(long)))
		spread = make([]float64, nb)
		for range 2 + form.IntN(4) {
			w := int(math.Max(2, m(between(2, 12))))
			from, level := form.IntN(max(1, nb-w)), between(0.5, 1.5)
			for k := from; k < min(nb, from+w); k++ {
				spread[k] = max(spread[k], level)
			}
		}
	}
	lo, hi := 0.0, 0.0
	for _, q := range pts {
		lo, hi = min(lo, q.at), max(hi, q.at)
	}
	for i := range pts {
		pts[i].at -= lo
	}
	span = max(hi-lo, float64(len(spread)))
	return pts, spread, span
}

// noisePower makes the averaged power of the profile of noise, in m² of one bin
// of one interval, and where its middle lies. noise is the level of the
// receiver in those units.
// nearScale is how far, in bins, the bright part of a target lies nearer than
// the middle of its chip: the chip is centred on all of the entity, and its far
// parts lie in the shadow of the near ones or face away. Measured from targets
// of the 6 h recordings: a gamma of shape 2 fits the median and quartiles of
// each mode (5, 6 and 4.5 bins), though the ground mode's longest tail is longer.
var nearScale = [3]float64{3.0, 3.6, 2.7}

// nearer draws that distance for noise, so that where its bright part lies in
// the chip tells nothing.
func nearer(r *rand.Rand, mode int) int {
	return int(math.Round(nearScale[mode] * (r.ExpFloat64() + r.ExpFloat64())))
}

func (m *measured) noisePower(r *rand.Rand, bin, noise float64, intervals int) (power []float64, ref float64) {
	form := r
	if m.noise.seed != 0 {
		form = rand.New(rand.NewPCG(m.noise.seed, 7))
	}
	pts, spread, span := m.noise.draw(form, r, bin, m.d.Mode)
	const margin = 8 // bins for the point response at both ends
	size := leastBins
	for float64(size) < span+2*margin && size < mostBins {
		size += 64
	}
	if m.noise.kind == kindRain {
		// Rain fills the beam, so every bin of the chip holds some.
		tilt := 0.6 * (2*r.Float64() - 1)
		spread = make([]float64, size)
		for k := range spread {
			spread[k] = 1 + tilt*(float64(k)/float64(size)-0.5)
		}
		span = float64(size)
	}
	middle := math.Round((float64(size) - span) / 2)
	shift := max(min(middle, 2), middle+float64(r.IntN(5)-2-nearer(r, m.d.Mode)))
	if m.noise.kind == kindRain {
		shift = 0
	}
	// Expected power of the signal in each bin, to scale it: of the points, and
	// of the clutter that is spread.
	pointMean, spreadMean := make([]float64, size), make([]float64, size)
	amp := func(x float64) float64 { // the point response in amplitude
		x = x / oversample / windowWidth
		return math.Sqrt(max(undB(-36), math.Exp(-4*math.Ln2*x*x)))
	}
	for _, q := range pts {
		c := q.at + shift
		for k := max(0, int(c)-4); k <= min(size-1, int(c)+5); k++ {
			a := amp(float64(k) - c)
			pointMean[k] += q.sigma * a * a
		}
	}
	for k, v := range spread {
		if j := k + int(shift); j >= 0 && j < size {
			spreadMean[j] += v
		}
	}
	// The detection cell that holds most must hold the excess that passed.
	n := min(size, max(1, int(m.mode.Cell/bin)))
	best, sum := 0.0, 0.0
	for k := range size {
		sum += pointMean[k] + spreadMean[k]
		if k >= n {
			sum -= pointMean[k-n] + spreadMean[k-n]
		}
		best = max(best, sum)
	}
	looks := float64(m.sys.looks[m.d.Mode])
	a := noise * float64(n) * m.excess / looks / max(best, 1e-12)

	// A breaking wave decorrelates within some milliseconds (Rosenberg 2012), so
	// each interval sees it anew; other points hold their phase.
	flicker := m.noise.kind == kindSea
	field := make([]complex128, size)
	for _, q := range pts {
		if flicker {
			break
		}
		c, phase := q.at+shift, 2*math.Pi*r.Float64()
		s, co := math.Sincos(phase)
		for k := max(0, int(c)-4); k <= min(size-1, int(c)+5); k++ {
			v := math.Sqrt(a*q.sigma) * amp(float64(k)-c)
			field[k] += complex(v*co, v*s)
		}
	}
	power = make([]float64, size)
	g := math.Sqrt(noise / 2)
	rho, rest := complex(neighbour, 0), complex(math.Sqrt(1-neighbour*neighbour), 0)
	for range intervals {
		if flicker {
			clear(field)
			for _, q := range pts {
				c, z := q.at+shift, complex(r.NormFloat64(), r.NormFloat64())*complex(math.Sqrt(a*q.sigma/2), 0)
				for k := max(0, int(c)-4); k <= min(size-1, int(c)+5); k++ {
					field[k] += z * complex(amp(float64(k)-c), 0)
				}
			}
		}
		last, lastC := complex(r.NormFloat64(), r.NormFloat64()), complex(r.NormFloat64(), r.NormFloat64())
		for k, f := range field {
			w := complex(r.NormFloat64(), r.NormFloat64())
			nz := rho*last + rest*w
			last = nz
			f += complex(g, 0) * nz
			if len(spread) > 0 {
				// Clutter spread over range is new in each interval, and alike in
				// neighbouring bins as noise is.
				wc := complex(r.NormFloat64(), r.NormFloat64())
				cl := rho*lastC + rest*wc
				lastC = cl
				f += complex(math.Sqrt(a*spreadMean[k]/2), 0) * cl
			}
			power[k] += (real(f)*real(f) + imag(f)*imag(f)) / float64(intervals)
		}
	}
	return power, shift + span/2
}
