package mti

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/jmbrittain25/multi-int-sim/internal/class"
	"github.com/jmbrittain25/multi-int-sim/internal/feed"
	"github.com/jmbrittain25/multi-int-sim/internal/geo"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi/signature"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi/world"
	"github.com/jmbrittain25/multi-int-sim/internal/wire"
)

// The classes that docs/hifi/checks/fluctuation.py looks at closely.
var fluctClasses = []string{"car", "tractor_trailer", "fishing_boat", "container_ship", "airliner", "business_jet"}

// TestFluctuationDump writes what docs/hifi/checks/fluctuation.py needs: RCS
// over aspect, pairs of looks at one entity, series over satellite passes, and
// the files of two runs, without and with the harsh preset. It runs only with
// FLUCT_DUMP set to a folder; FLUCT_DUMP_SECONDS says how long the runs are.
func TestFluctuationDump(t *testing.T) {
	dir := os.Getenv("FLUCT_DUMP")
	if dir == "" {
		t.Skip("FLUCT_DUMP is not set")
	}
	seconds, _ := strconv.Atoi(os.Getenv("FLUCT_DUMP_SECONDS"))
	if seconds == 0 {
		seconds = 7200
	}
	create := func(name, head string) *bufio.Writer {
		f, err := os.Create(dir + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		w := bufio.NewWriter(f)
		t.Cleanup(func() { w.Flush(); f.Close() })
		fmt.Fprintln(w, head)
		return w
	}
	s, w := newSystem(t, 1, func(c *Config) { c.Fluctuation = Fluctuation{Preset: "harsh"} })
	f := s.fluct
	only := func(cfg Fluctuation) *fluctuation {
		g, err := newFluctuation(s.env, cfg, len(s.sats))
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	multipath := only(Fluctuation{Multipath: presets["harsh"].Multipath})

	// One entity of each class, standing level, as the state of a look.
	first := map[string]int{}
	byClass := map[string][]int{}
	for i, e := range w.Entities() {
		byClass[e.Class.ID] = append(byClass[e.Class.ID], i)
		if _, ok := first[e.Class.ID]; !ok {
			first[e.Class.ID] = i
		}
	}
	level := func(num int) world.State {
		st := w.States()[num]
		st.Pitch, st.Roll = 0, 0
		switch st.Domain = w.Entities()[num].Class.Kind; st.Domain {
		case wire.Ground:
			st.Phase = "driving"
		case wire.Maritime:
			st.Phase = "underway"
		default:
			st.Phase = "cruise"
		}
		if st.Domain == wire.Maritime && !world.IsWater(st.Lon, st.Lat) {
			st.Lon, st.Lat = 33.5, 34.3 // at sea, south of Cyprus
		}
		return st
	}
	band := func(k wire.Kind) float64 {
		switch k {
		case wire.Maritime:
			return s.cfg.Maritime.Bandwidth
		case wire.Air:
			return s.cfg.Air.Bandwidth
		}
		return s.cfg.Ground.Bandwidth
	}
	looks := func(g *fluctuation, st *world.State, az, el float64, id string, sat int, at time.Time) (off, on float64, po, pn signature.Profile) {
		m := s.models[st.Num]
		l := signature.Look{Az: az, El: el, Frequency: s.cfg.Radar.Frequency, Bandwidth: band(st.Domain), Pol: "HH"}
		off, po = m.Measure(l, window)
		vm, vl := g.vary(&Dwell{ID: id, Sat: sat, Mid: at}, st, m, l)
		on, pn = vm.Measure(vl, window)
		cal, _ := g.calibration(sat)
		return off, on * undB(cal), po, pn
	}

	r0 := rand.New(rand.NewPCG(5, 5))

	// RCS over aspect at 30 degrees up, and over elevation broadside.
	aspect := create("aspect.csv", "class,az,off,on")
	elev := create("elevation.csv", "class,el,off,multipath,on")
	for _, id := range fluctClasses {
		st := level(first[id])
		for i := range 1440 {
			az := float64(i) / 4
			off, on, _, _ := looks(f, &st, az, 30, fmt.Sprintf("aspect-%s-%d", id, i), i%32, start.Add(time.Duration(i)*time.Second))
			fmt.Fprintf(aspect, "%s,%.2f,%.5g,%.5g\n", id, az, off, on)
		}
		for i := range 1300 {
			el := 5 + float64(i)*0.05
			tag, at := fmt.Sprintf("elev-%s-%d", id, i), start.Add(time.Duration(i)*time.Second)
			off, mp, _, _ := looks(multipath, &st, 80, el, tag, 0, at)
			_, on, _, _ := looks(f, &st, 80, el, tag, 0, at)
			fmt.Fprintf(elev, "%s,%.2f,%.5g,%.5g,%.5g\n", id, el, off, mp, on)
		}
	}

	// Each effect alone, at the same looks.
	effects := create("effects.csv", "class,effect,off,on")
	h := presets["harsh"]
	alone := []struct {
		name string
		f    *fluctuation
	}{{"attitude", only(Fluctuation{Attitude: h.Attitude})}, {"vibration", only(Fluctuation{Vibration: h.Vibration})}, {"flicker", only(Fluctuation{Flicker: h.Flicker})},
		{"multipath", only(Fluctuation{Multipath: h.Multipath})}, {"obscuration", only(Fluctuation{Obscuration: h.Obscuration})}, {"load", only(Fluctuation{Load: h.Load})},
		{"calibration", only(Fluctuation{Calibration: h.Calibration})}, {"harsh", f}}
	for _, id := range fluctClasses {
		re := rand.New(rand.NewPCG(6, 6))
		for k := range 600 {
			st := level(byClass[id][k%len(byClass[id])])
			az, el, sat := 360*re.Float64(), 15+45*re.Float64(), re.IntN(32)
			for _, a := range alone {
				off, on, _, _ := looks(a.f, &st, az, el, fmt.Sprint("effect-", k), sat, start.Add(time.Duration(k)*time.Minute))
				fmt.Fprintf(effects, "%s,%s,%.5g,%.5g\n", id, a.name, off, on)
			}
		}
	}

	// What a screen hides, when there is one, and what waves hide, against the
	// grazing angle.
	cover := create("cover.csv", "class,hs,el,off,on")
	screens := only(Fluctuation{Obscuration: Obscuration{Chance: 1, Height: presets["harsh"].Obscuration.Height, Distance: presets["harsh"].Obscuration.Distance,
		Width: presets["harsh"].Obscuration.Width, Loss: presets["harsh"].Obscuration.Loss}})
	for _, id := range []string{"car", "tractor_trailer"} {
		st := level(first[id])
		for i := range 3000 {
			az, el := 360*r0.Float64(), 6+64*r0.Float64()
			off, on, _, _ := looks(screens, &st, az, el, fmt.Sprintf("cover-%s-%d", id, i), 0, start)
			fmt.Fprintf(cover, "%s,0,%.2f,%.5g,%.5g\n", id, el, off, on)
		}
	}
	for _, id := range []string{"fishing_boat", "patrol_boat", "container_ship"} {
		m := s.models[first[id]]
		for _, hs := range []float64{1.25, 2.5, 4} {
			for range 1500 {
				az, el := 360*r0.Float64(), 6+64*r0.Float64()
				l := signature.Look{Az: az, El: el, Frequency: s.cfg.Radar.Frequency, Bandwidth: s.cfg.Maritime.Bandwidth, Pol: "HH"}
				on := m.With(&signature.Variation{Seed: r0.Uint64(), Waves: &signature.Waves{Crest: hs / 4, Reach: 39 * hs / 2, Pass: 0.1}}).RCS(l)
				fmt.Fprintf(cover, "%s,%.2f,%.2f,%.5g,%.5g\n", id, hs, el, m.RCS(l), on)
			}
		}
	}

	// Pairs of looks at one entity: the same look later, small and large turns,
	// another satellite, another day.
	const size = 512
	type change struct {
		name string
		daz  float64
		dt   time.Duration
		dsat int
	}
	changes := []change{{"again", 0, 30 * time.Second, 0}, {"0.1deg", 0.1, 30 * time.Second, 0}, {"1deg", 1, 60 * time.Second, 0},
		{"5deg", 5, 120 * time.Second, 0}, {"20deg", 20, 300 * time.Second, 0}, {"other_sat", 0, 600 * time.Second, 1}, {"next_day", 0, 24 * time.Hour, 0}}
	pairs := create("pairs.csv", "class,entity,az,el,change,off0,off1,on0,on1")
	var profiles []float64
	chip := func(p signature.Profile) []float64 {
		o := make([]float64, size)
		shift := size/2 - int(p.Ref)
		for i, v := range p.Sigma {
			if j := i + shift; j >= 0 && j < size {
				o[j] = v
			}
		}
		return o
	}
	r := rand.New(rand.NewPCG(4, 4))
	const entities = 150
	for _, id := range fluctClasses {
		nums := byClass[id]
		for k := range entities {
			num := nums[k%len(nums)]
			st := level(num)
			az, el := 360*r.Float64(), 15+45*r.Float64()
			sat := r.IntN(32)
			at := start.Add(time.Duration(r.IntN(3600)) * time.Second)
			tag := fmt.Sprintf("pair-%s-%d", id, k)
			off0, on0, po0, pn0 := looks(f, &st, az, el, tag, sat, at)
			profiles = append(profiles, chip(po0)...)
			profiles = append(profiles, chip(pn0)...)
			for j, c := range changes {
				off1, on1, po1, pn1 := looks(f, &st, az+c.daz, el, fmt.Sprintf("%s-%d", tag, j), (sat+c.dsat)%32, at.Add(c.dt))
				fmt.Fprintf(pairs, "%s,%d,%.2f,%.2f,%s,%.5g,%.5g,%.5g,%.5g\n", id, num, az, el, c.name, off0, off1, on0, on1)
				profiles = append(profiles, chip(po1)...)
				profiles = append(profiles, chip(pn1)...)
			}
		}
	}
	saveNpy(t, dir+"/pairs_profiles.npy", profiles, len(fluctClasses), entities, len(changes)+1, 2, size)

	// Every 10 s for two hours, the looks of all satellites in view at some
	// entities of each class as they move about.
	passes := create("passes.csv", "class,entity,sat,t,grazing,az,el,off,on")
	var picked []int
	for _, c := range class.All {
		n := 0
		for _, num := range byClass[c.ID] {
			if n < 12 && w.States()[num].Phase != "away" {
				picked = append(picked, num)
				n++
			}
		}
	}
	pw := newWorld(t, 1)
	for sec := range 7200 {
		if sec%10 == 0 {
			now := pw.Now()
			for k, sat := range s.sats {
				pos, _ := sat.At(now)
				for _, num := range picked {
					st := pw.States()[num]
					if st.Phase == "away" || !moves(&st) {
						continue
					}
					sight := pos.Sub(st.Pos)
					upv := st.Pos.Scale(1 / st.Pos.Norm())
					graz := math.Asin(sight.Dot(upv)/sight.Norm()) * 180 / math.Pi
					if graz < s.cfg.MinGrazing || graz > s.cfg.MaxGrazing {
						continue
					}
					az, el := st.Aspect(pos)
					m := s.models[num]
					l := signature.Look{Az: az, El: el, Frequency: s.cfg.Radar.Frequency, Bandwidth: band(st.Domain), Pol: "HH"}
					off := m.RCS(l)
					vm, vl := f.vary(&Dwell{ID: fmt.Sprintf("%s-%s", sat.Name, now.Format(time.RFC3339)), Sat: k, Mid: now}, &st, m, l)
					cal, _ := f.calibration(k)
					fmt.Fprintf(passes, "%s,%d,%d,%d,%.2f,%.2f,%.2f,%.5g,%.5g\n", w.Entities()[num].Class.ID, num, k, sec, graz, az, el, off, vm.RCS(vl)*undB(cal))
				}
			}
		}
		pw.Step()
	}

	// Two runs of the whole radar, without and with the preset.
	for _, on := range []bool{false, true} {
		name := "files_off.csv"
		if on {
			name = "files_on.csv"
		}
		out := create(name, "t,mode,sat,entity,class,domain,az,el,grazing,rcs,rcs_sigma,snr,extent_m,profile_m,length,nees,range_z")
		rs, rw := newSystem(t, 1, func(c *Config) {
			if on {
				c.Fluctuation = Fluctuation{Preset: "harsh"}
			}
		})
		sat := map[string]int{}
		for i, x := range rs.sats {
			sat[x.Name] = i
		}
		collect(t, rs, rw, seconds, func(it hifi.Item, d *feed.Detection, truth []world.State) {
			if it.Note != "" || len(truth) != 1 {
				return
			}
			x := truth[0]
			e := rw.Entities()[x.Num]
			az, el := x.Aspect(d.Platform.Pos)
			k := ground
			for i, m := range modeNames {
				if d.Mode == m {
					k = i
				}
			}
			p := make([]float64, len(d.HRR.Profile))
			for i, v := range d.HRR.Profile {
				p[i] = undB(float64(v))
			}
			noise := undB(d.HRR.Noise)
			a, b := extent(p, noise, 3, int(math.Ceil(gaps[k]/d.HRR.BinSpacing)))
			// What stands 10 dB over noise, first to last, as a reader might take it.
			lo, hi := -1, 0
			for i, v := range p {
				if v > 10*noise {
					if lo < 0 {
						lo = i
					}
					hi = i
				}
			}
			at := geo.ToECEF(d.Position.Lon, d.Position.Lat, d.Position.Alt)
			nees := solve(geo.Cov3(d.Position.Cov), at.Sub(x.Pos))
			z := (d.Range - x.Pos.Sub(d.Platform.Pos).Norm()) / d.RangeSigma
			fmt.Fprintf(out, "%.1f,%s,%d,%s,%s,%s,%.2f,%.2f,%.2f,%.3f,%.3f,%.2f,%.2f,%.2f,%.2f,%.3f,%.3f\n", d.Collected.Sub(start).Seconds(), d.Mode, sat[d.Header.Sensor], e.ID, e.Class.ID, x.Domain,
				az, el, d.Grazing, d.RCS, d.RCSSigma, d.SNR, float64(b-a+1)*d.HRR.BinSpacing, float64(max(0, hi-lo+1))*d.HRR.BinSpacing, e.Length, nees, z)
		})
	}
	j, _ := json.Marshal(class.All)
	if err := os.WriteFile(dir+"/classes.json", j, 0o644); err != nil {
		t.Fatal(err)
	}
}

func newWorld(t testing.TB, scale float64) *world.World {
	wc := world.Defaults()
	wc.Seed, wc.Start, wc.Scale = 1, start, scale
	w, err := world.New(wc)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// saveNpy writes numbers as a NumPy array of 32-bit floats.
func saveNpy(t testing.TB, name string, x []float64, shape ...int) {
	dims := ""
	for _, n := range shape {
		dims += fmt.Sprintf("%d,", n)
	}
	h := fmt.Sprintf("{'descr': '<f4', 'fortran_order': False, 'shape': (%s), }", dims)
	for (len(h)+11)%64 != 0 {
		h += " "
	}
	h += "\n"
	b := append([]byte("\x93NUMPY\x01\x00"), byte(len(h)), byte(len(h)>>8))
	b = append(b, h...)
	for _, v := range x {
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(float32(v)))
	}
	if err := os.WriteFile(name, b, 0o644); err != nil {
		t.Fatal(err)
	}
}
