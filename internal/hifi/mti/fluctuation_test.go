package mti

import (
	"context"
	"fmt"
	"hash/fnv"
	"math"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/jmbrittain25/multi-int-sim/internal/hifi"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi/signature"
)

// filesOf hashes every file of a run of some seconds, with its truth.
func filesOf(t *testing.T, change func(*Config), seconds int) (int, uint64) {
	s, w := newSystem(t, 1, change)
	h := fnv.New64a()
	n := 0
	for range seconds {
		err := s.Step(context.Background(), func(it hifi.Item) {
			b, err := it.Data()
			if err != nil {
				t.Fatal(err)
			}
			h.Write(b)
			h.Write([]byte(it.Note))
			for _, e := range it.Entities {
				h.Write([]byte(e))
			}
			n++
		})
		if err != nil {
			t.Fatal(err)
		}
		w.Step()
	}
	return n, h.Sum64()
}

// Without the block the files are those from before it was added (commit
// 2e3020b), but for noise, which since lies in its chip as targets do: 1,193
// files in the first 300 s at full scale, and 3,379 with two files of noise for
// each detection. Change the numbers only when the radar is changed on purpose.
func TestFluctuationOffIsAsBefore(t *testing.T) {
	var cfg Config
	if err := yaml.Unmarshal([]byte("fluctuation: {}\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Fluctuation.on() {
		t.Fatal("an empty block switches something on")
	}
	for _, c := range []struct {
		noise float64
		files int
		sum   uint64
	}{{0, 1193, 0x37a2136693ec8758}, {2, 3379, 0xf825649e1748e335}} {
		n, h := filesOf(t, func(x *Config) { x.Fluctuation, x.Noise.Ratio = cfg.Fluctuation, c.noise }, 300)
		if n != c.files || h != c.sum {
			t.Errorf("noise %g: %d files with hash %016x, not %d with %016x as before", c.noise, n, h, c.files, c.sum)
		}
	}
	if b, _ := yaml.Marshal(Defaults()); strings.Contains(string(b), "fluctuation") {
		t.Error("the settings that a run keeps name the block when it is off")
	}
}

func TestFluctuationSettings(t *testing.T) {
	var c struct {
		F Fluctuation `yaml:"fluctuation"`
	}
	if err := yaml.Unmarshal([]byte("fluctuation: {preset: harsh, calibration_db: 0, multipath: {diffuse: 0.1}}"), &c); err != nil {
		t.Fatal(err)
	}
	h := presets["harsh"]
	if c.F.Calibration != 0 || c.F.Multipath.Diffuse != 0.1 || c.F.Flicker != h.Flicker || !c.F.Multipath.Enabled || c.F.Load != h.Load {
		t.Errorf("settings over the preset: %+v", c.F)
	}
	// What a run keeps reads back the same.
	b, _ := yaml.Marshal(c)
	var again struct {
		F Fluctuation `yaml:"fluctuation"`
	}
	if err := yaml.Unmarshal(b, &again); err != nil || again.F != c.F {
		t.Errorf("read back as %+v (%v) from\n%s", again.F, err, b)
	}
	for _, bad := range []string{"fluctuation: {preset: mild}", "fluctuation: {flicker: 2}", "fluctuation: {obscuration: {chance: 2, height_m: 1}}", "fluctuation: {load: {level_db: -1}}"} {
		var c struct {
			F Fluctuation `yaml:"fluctuation"`
		}
		err := yaml.Unmarshal([]byte(bad), &c)
		if err == nil {
			err = c.F.check()
		}
		if err == nil {
			t.Errorf("%s is taken", bad)
		}
	}
	// From Go, the name alone is enough, and it is written out in full.
	f := Fluctuation{Preset: "harsh"}
	b, _ = yaml.Marshal(f)
	var read Fluctuation
	if err := yaml.Unmarshal(b, &read); err != nil || read.Flicker != h.Flicker {
		t.Errorf("preset from Go read back as %+v, %v", read, err)
	}
	if err := f.check(); err != nil || f.Flicker != h.Flicker {
		t.Errorf("preset from Go: %+v, %v", f, err)
	}
}

// The draws come from a stream of their own: the radar's own stream is where
// it would be without them.
func TestFluctuationDrawsAreItsOwn(t *testing.T) {
	plain, _ := newSystem(t, 1, nil)
	s, w := newSystem(t, 1, func(c *Config) { c.Fluctuation = Fluctuation{Preset: "harsh"} })
	st := w.States()[0]
	l := signature.Look{Az: 30, El: 40, Frequency: s.cfg.Radar.Frequency, Bandwidth: 600e6, Pol: "HH"}
	for i := range 100 {
		s.fluct.vary(&Dwell{ID: fmt.Sprint("d", i), Mid: start}, &st, s.models[0], l)
	}
	if a, b := plain.rnd.Uint64(), s.rnd.Uint64(); a != b {
		t.Error("the fluctuation draws from the radar's stream")
	}
}

// The RCS that decides the detection and the profile in the file are of one
// look, and a look made again draws the same.
func TestFluctuationDecisionAndFileAgree(t *testing.T) {
	s, w := newSystem(t, 1, func(c *Config) { c.Fluctuation = Fluctuation{Preset: "harsh"} })
	checked, differ := 0, 0
	s.OnDwell = func(d *Dwell) {
		for _, a := range s.active {
			st := w.States()[a.num].After(d.Mid.Sub(w.Now()).Seconds())
			found := s.illuminate(d, s.modes[d.Mode], st, nil)
			if len(found) == 0 || found[0].members[0].model == nil {
				continue
			}
			x := found[0].members[0]
			rcs, p := x.model.Measure(x.look, window)
			again := s.illuminate(d, s.modes[d.Mode], st, nil)[0].members[0]
			if rcs != x.rcs || again.rcs != x.rcs || len(p.Sigma) == 0 {
				t.Errorf("%s: RCS %v when deciding, %v with the profile, %v looked at again", d.ID, x.rcs, rcs, again.rcs)
			}
			if x.rcs != s.models[a.num].RCS(x.look) {
				differ++
			}
			checked++
		}
	}
	for range 60 {
		s.Step(context.Background(), func(hifi.Item) {})
		w.Step()
	}
	if checked < 50 || differ < checked*9/10 {
		t.Errorf("%d looks checked, %d differ from the steady model", checked, differ)
	}
}

func TestFluctuationSameSeedSameFiles(t *testing.T) {
	on := func(c *Config) { c.Fluctuation = Fluctuation{Preset: "harsh"} }
	n1, a := filesOf(t, on, 120)
	n2, b := filesOf(t, on, 120)
	_, off := filesOf(t, nil, 120)
	if a != b || n1 != n2 {
		t.Error("two runs with one seed differ")
	}
	if a == off {
		t.Error("the preset changes nothing")
	}
}

// Each satellite keeps its own gain error, of the stated spread.
func TestFluctuationCalibration(t *testing.T) {
	s, _ := newSystem(t, 1, func(c *Config) { c.Fluctuation = Fluctuation{Calibration: 1.5} })
	sum, sq := 0.0, 0.0
	for i := range s.sats {
		b, sigma := s.fluct.calibration(i)
		if again, _ := s.fluct.calibration(i); again != b || sigma != 1.5 {
			t.Fatal("the gain error of a satellite changes")
		}
		sum, sq = sum+b, sq+b*b
	}
	n := float64(len(s.sats))
	if rms := math.Sqrt(sq/n - sum*sum/n/n); rms < 1 || rms > 2.1 {
		t.Errorf("gain errors spread by %.2f dB over %d satellites", rms, len(s.sats))
	}
	if b, _ := (*fluctuation)(nil).calibration(3); b != 0 {
		t.Error("no fluctuation has a gain error")
	}
}

// What the preset costs: a second of the radar with every file made, off and on.
func BenchmarkStepFiles(b *testing.B) {
	for _, name := range []string{"off", "harsh"} {
		b.Run(name, func(b *testing.B) {
			s, w := newSystem(b, 1, func(c *Config) {
				if name != "off" {
					c.Fluctuation = Fluctuation{Preset: name}
				}
			})
			n := 0
			for b.Loop() {
				s.Step(context.Background(), func(it hifi.Item) { it.Data(); n++ })
				b.StopTimer()
				w.Step()
				b.StartTimer()
			}
			b.ReportMetric(float64(n)/float64(b.N), "files/op")
		})
	}
}
