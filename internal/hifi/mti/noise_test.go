package mti

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"regexp"
	"strings"
	"testing"

	"github.com/jmbrittain25/multi-int-sim/internal/feed"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi"
)

// file is one emitted file, with the ID taken out of its content.
type file struct {
	it   hifi.Item
	data []byte
	d    *feed.Detection
}

var idField = regexp.MustCompile(`"id":"mti-\d+"`)

func run(t *testing.T, ratio float64, seconds int) []file {
	t.Helper()
	s, w := newSystem(t, 1, func(c *Config) { c.Noise.Ratio = ratio })
	var out []file
	for range seconds {
		if err := s.Step(context.Background(), func(it hifi.Item) {
			b, err := it.Data()
			if err != nil {
				t.Fatal(err)
			}
			d := new(feed.Detection)
			if err := json.Unmarshal(b, d); err != nil {
				t.Fatal(err)
			}
			out = append(out, file{it, idField.ReplaceAll(b, nil), d})
		}); err != nil {
			t.Fatal(err)
		}
		w.Step()
	}
	return out
}

// Noise changes none of the true detections of a seed, only the numbering.
func TestNoiseLeavesTargetsAlone(t *testing.T) {
	quiet, noisy := run(t, 0, 600), run(t, 3, 600)
	var a, b []file
	for _, f := range quiet {
		if len(f.it.Entities) > 0 {
			a = append(a, f)
		}
	}
	for _, f := range noisy {
		if len(f.it.Entities) > 0 {
			b = append(b, f)
		}
	}
	if len(a) != len(b) || len(a) < 500 {
		t.Fatalf("%d true detections without noise, %d with", len(a), len(b))
	}
	for i := range a {
		if !bytes.Equal(a[i].data, b[i].data) || a[i].it.Note != b[i].it.Note {
			t.Fatalf("true detection %d differs:\n%s\n%s", i, a[i].data, b[i].data)
		}
	}
	if len(noisy) < 3*len(quiet) {
		t.Errorf("%d files with noise at 3, %d without", len(noisy), len(quiet))
	}
}

// Each mode delivers about the ratio asked for, in kinds that name themselves.
func TestNoiseRatio(t *testing.T) {
	for _, ratio := range []float64{0.1, 2} {
		var real, noise [3]float64
		kinds := map[string]int{}
		for _, f := range run(t, ratio, 1800) {
			k := 0
			for i, m := range modeNames {
				if f.d.Mode == m {
					k = i
				}
			}
			if len(f.it.Entities) > 0 {
				real[k]++
				continue
			}
			noise[k]++
			kind := strings.Fields(f.it.Note)[0]
			kinds[kind]++
			if spot := strings.Contains(f.it.Note, "spot:"); spot != (kind == kindTurbine) && (kind == kindTurbine || kind == kindSea || kind == kindRain || kind == kindThermal) {
				t.Errorf("note %q", f.it.Note)
			}
		}
		for k := range 3 {
			got := noise[k] / real[k]
			t.Logf("ratio %g, %s: %.0f true, %.0f noise, %.3f", ratio, modeNames[k], real[k], noise[k], got)
			if math.Abs(got/ratio-1) > 0.08 {
				t.Errorf("ratio %g, %s: got %.3f", ratio, modeNames[k], got)
			}
		}
		t.Logf("kinds %v", kinds)
		for _, k := range []string{kindThermal, kindSea, kindCoast, kindLand, kindRain, kindDiscrete} {
			if ratio > 1 && kinds[k] == 0 {
				t.Errorf("no %s at ratio %g", k, ratio)
			}
		}
	}
}

// What the profiles of each kind look like: spikes are short, spread clutter
// is long and even, and noise has nothing that stands out.
func TestNoiseProfiles(t *testing.T) {
	type stat struct{ n, short, even float64 }
	by := map[string]*stat{}
	for _, f := range run(t, 3, 900) {
		kind := "target"
		if len(f.it.Entities) == 0 {
			kind = strings.Fields(f.it.Note)[0]
		}
		if f.d.Mode == "air" {
			continue
		}
		p := f.d.HRR.Profile
		// How far apart the outer bins lie that are within 10 dB of the peak and
		// 8 dB over the noise, which noise alone seldom is; and how many bins
		// are 3 dB over it.
		top := float32(-1000)
		for _, v := range p {
			top = max(top, v)
		}
		least := max(float64(top)-10, f.d.HRR.Noise+8)
		first, last, over := -1, -1, 0
		for i, v := range p {
			if float64(v) > least {
				if first < 0 {
					first = i
				}
				last = i
			}
			if float64(v)-f.d.HRR.Noise > 3 {
				over++
			}
		}
		st := by[kind]
		if st == nil {
			st = &stat{}
			by[kind] = st
		}
		st.n++
		if first >= 0 && float64(last-first+1)*f.d.HRR.BinSpacing < 5 {
			st.short++
		}
		if float64(over) > 0.3*float64(len(p)) {
			st.even++
		}
	}
	for k, st := range by {
		t.Logf("%-16s %5.0f files: short %.2f, spread %.2f", k, st.n, st.short/st.n, st.even/st.n)
	}
	if s := by[kindSea]; s == nil || s.short/s.n < 0.6 {
		t.Errorf("sea spikes should be short")
	}
	for _, k := range []string{kindRain, kindCoast} {
		if s := by[k]; s == nil || s.even/s.n < 0.5 {
			t.Errorf("%s should be spread", k)
		}
	}
}
