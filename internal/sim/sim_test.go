package sim

import (
	"slices"
	"testing"
	"time"
)

var t0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func small() Config {
	c := Defaults()
	c.Ground, c.Maritime, c.Air = 400, 300, 300
	return c
}

func start(c Config) *World {
	w := NewWorld(c, t0)
	w.Orbits()
	w.SetTasks(NewTasker(c, t0).Plan(t0))
	return w
}

func TestRepeatable(t *testing.T) {
	a, b := start(small()), start(small())
	for i := 0; i < 30; i++ {
		if !slices.Equal(a.Step(), b.Step()) {
			t.Fatalf("second %d differs between two runs with one seed", i)
		}
	}
}

func BenchmarkSecond(b *testing.B) {
	w := start(Defaults())
	n := 0
	for b.Loop() {
		n += len(w.Step())
	}
	b.ReportMetric(float64(n)/float64(b.N), "meas/s")
}
