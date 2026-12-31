// Package degrade makes the feeds worse on purpose, to measure what trackers and
// checks withstand: files that come late or never, places that are wrong,
// sensors that are off by a constant, classifiers that are surer than they should
// be, and entities whose own reports are false.
//
// It stands between the sensors and their delivery. With the settings of the
// zero value it changes nothing, not even the random draws, so that a run is
// the same files as before.
package degrade

import (
	"fmt"
	"math"
	"time"

	"github.com/jmbrittain25/multi-int-sim/internal/feed"
)

// Window is a stretch of simulated time, counted from the start of the run.
type Window struct {
	From time.Duration `yaml:"from"`
	To   time.Duration `yaml:"to"`
}

// Pair is two numbers, such as metres east and north.
type Pair [2]float64

// IsZero lets an unset pair be left out of a run's settings.
func (p Pair) IsZero() bool { return p == Pair{} }

// Feed says how much worse one feed is than it would be. The zero value changes
// nothing.
type Feed struct {
	Off     bool     `yaml:"off,omitempty"`     // nothing of it arrives
	Drop    float64  `yaml:"drop,omitempty"`    // share of its files that never arrive
	Outages []Window `yaml:"outages,omitempty"` // when nothing is collected

	// A file arrives after DelayFactor times its usual delay, plus DelayAdd and
	// up to DelayJitter, different for each file, which mixes their order.
	DelayFactor float64       `yaml:"delay_factor,omitempty"` // 0 means 1
	DelayAdd    time.Duration `yaml:"delay_add,omitempty"`
	DelayJitter time.Duration `yaml:"delay_jitter,omitempty"`

	ErrorM      float64 `yaml:"error_m,omitempty"`      // further error of every place, one sigma on each axis, which the file does not own up to
	SigmaFactor float64 `yaml:"sigma_factor,omitempty"` // the stated uncertainty times this; below 1 claims more than is so; 0 means 1

	OffsetM       Pair    `yaml:"offset_m,omitempty,flow"`   // constant error of every place, east and north
	SensorOffsetM float64 `yaml:"sensor_offset_m,omitempty"` // each sensor a constant error of its own, one sigma on each axis

	// For the classifier and the signals feed, which say what kind of thing it is.
	Overconfidence float64 `yaml:"overconfidence,omitempty"` // power on stated probabilities: above 1 surer than warranted; 0 means 1
	Wrong          float64 `yaml:"wrong,omitempty"`          // share of answers replaced by a confident wrong one
}

func (f *Feed) delays() bool {
	return f.DelayFactor != 0 && f.DelayFactor != 1 || f.DelayAdd != 0 || f.DelayJitter != 0
}

func (f *Feed) moves() bool {
	return f.ErrorM != 0 || !f.OffsetM.IsZero() || f.SensorOffsetM != 0
}

func (f *Feed) check(name string) error {
	for _, x := range []struct {
		what string
		v    float64
		most float64
	}{{"drop", f.Drop, 1}, {"wrong", f.Wrong, 1}, {"delay_factor", f.DelayFactor, 1000}, {"error_m", f.ErrorM, 1e6},
		{"sigma_factor", f.SigmaFactor, 1000}, {"sensor_offset_m", f.SensorOffsetM, 1e6}, {"overconfidence", f.Overconfidence, 100}} {
		if x.v < 0 || x.v > x.most || math.IsNaN(x.v) {
			return fmt.Errorf("quality.%s.%s must be between 0 and %g, not %g", name, x.what, x.most, x.v)
		}
	}
	if f.DelayAdd < 0 || f.DelayJitter < 0 {
		return fmt.Errorf("quality.%s: a delay cannot be taken away", name)
	}
	for _, w := range f.Outages {
		if w.To <= w.From {
			return fmt.Errorf("quality.%s: an outage from %v to %v is empty", name, w.From, w.To)
		}
	}
	return nil
}

// Config says how much worse each feed is.
type Config struct {
	MTI            Feed `yaml:"mti,omitempty"`
	Signals        Feed `yaml:"signals,omitempty"`
	Imagery        Feed `yaml:"imagery,omitempty"` // its outages and losses take the classifications of those images too
	Classification Feed `yaml:"classification,omitempty"`
	SelfReports    Feed `yaml:"self_reports,omitempty"`
}

func (c *Config) feed(name string) *Feed {
	switch name {
	case feed.MTI:
		return &c.MTI
	case feed.Signals:
		return &c.Signals
	case feed.Imagery:
		return &c.Imagery
	case feed.Classification:
		return &c.Classification
	case feed.SelfReports:
		return &c.SelfReports
	}
	return nil
}

// Lies says how many of those that report themselves do so falsely, in each way.
// An entity can lie in more than one way.
type Lies struct {
	FalsePosition float64 `yaml:"false_position,omitempty"` // share that report a place where they are not
	CopiedID      float64 `yaml:"copied_id,omitempty"`      // share that send another's address and name
	IDChange      float64 `yaml:"id_change,omitempty"`      // share that take a new address during the run
	FalseType     float64 `yaml:"false_type,omitempty"`     // share that state another kind, and maybe size

	// OffsetKm is how far a false place lies from the true one, at least and at
	// most; 0 means 5 to 40.
	OffsetKm Pair `yaml:"offset_km,omitempty,flow"`
	// No lie begins before From. Each begins at a moment of its own in the
	// quarter of the run that follows.
	From time.Duration `yaml:"from,omitempty"`
}

func (l *Lies) any() bool {
	return l.FalsePosition > 0 || l.CopiedID > 0 || l.IDChange > 0 || l.FalseType > 0
}

// Check finds settings that make no sense.
func Check(c Config, l Lies) error {
	for name, f := range map[string]*Feed{feed.MTI: &c.MTI, feed.Signals: &c.Signals, feed.Imagery: &c.Imagery,
		feed.Classification: &c.Classification, feed.SelfReports: &c.SelfReports} {
		if err := f.check(name); err != nil {
			return err
		}
	}
	for what, v := range map[string]float64{"false_position": l.FalsePosition, "copied_id": l.CopiedID, "id_change": l.IDChange, "false_type": l.FalseType} {
		if v < 0 || v > 1 || math.IsNaN(v) {
			return fmt.Errorf("lies.%s is a share, between 0 and 1, not %g", what, v)
		}
	}
	if !l.OffsetKm.IsZero() && (l.OffsetKm[0] < 0 || l.OffsetKm[1] < l.OffsetKm[0]) {
		return fmt.Errorf("lies.offset_km needs a least and a most, not %v", l.OffsetKm)
	}
	if l.From < 0 {
		return fmt.Errorf("lies.from cannot be before the start")
	}
	return nil
}
