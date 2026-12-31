package degrade

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/jmbrittain25/multi-int-sim/internal/feed"
	"github.com/jmbrittain25/multi-int-sim/internal/geo"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi/mti"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi/sigint"
)

// Degrader applies the settings to the files of a run. All of its random draws
// depend on the seed and on what they are for, never on the order in which
// files come, so that a run repeats exactly.
type Degrader struct {
	cfg  Config
	lies Lies
	seed uint64
	// start of the run, from which outages count.
	start   time.Time
	classes map[string]string // of each entity, by its ID
	liars   map[string]*liar
	offsets map[[2]string][2]float64 // by feed and sensor, of those seen
	fresh   []feed.SensorOffset      // seen since the last time they were asked for
	answers []string                 // names that the signals analysts know
}

// New makes one. It is nil, which changes nothing, when nothing is asked for.
func New(env hifi.Env, cfg Config, lies Lies) (*Degrader, error) {
	if lies.OffsetKm.IsZero() {
		lies.OffsetKm = Pair{5, 40}
	}
	if err := Check(cfg, lies); err != nil {
		return nil, err
	}
	if !lies.any() && !cfg.any() {
		return nil, nil
	}
	d := &Degrader{cfg: cfg, lies: lies, seed: env.Seed, start: env.Start,
		classes: map[string]string{}, liars: map[string]*liar{}, offsets: map[[2]string][2]float64{}}
	for _, e := range env.World.Entities() {
		d.classes[e.ID] = e.Class.ID
	}
	for _, t := range sigint.Library {
		d.answers = append(d.answers, t.Name)
	}
	if lies.any() {
		d.assign(env)
	}
	return d, nil
}

func (c *Config) any() bool {
	for _, f := range []*Feed{&c.MTI, &c.Signals, &c.Imagery, &c.Classification, &c.SelfReports} {
		if f.Off || f.Drop > 0 || len(f.Outages) > 0 || f.delays() || f.moves() || f.SigmaFactor != 0 && f.SigmaFactor != 1 ||
			f.Overconfidence != 0 && f.Overconfidence != 1 || f.Wrong > 0 {
			return true
		}
	}
	return false
}

func (d *Degrader) rand(parts ...string) *rand.Rand {
	h := fnv.New64a()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return rand.New(rand.NewPCG(d.seed^0x6465677261646501, h.Sum64()))
}

// lost says whether a file of the feed is not delivered, and why.
func (d *Degrader) lost(f *Feed, id string, collected time.Time) bool {
	since := collected.Sub(d.start)
	if f.Off || slices.ContainsFunc(f.Outages, func(w Window) bool { return since >= w.From && since < w.To }) {
		return true
	}
	return f.Drop > 0 && d.rand("drop", id).Float64() < f.Drop
}

// arrives is when a file is delivered, no earlier than now.
func (d *Degrader) arrives(f *Feed, id string, collected, available, now time.Time) time.Time {
	if !f.delays() {
		return available
	}
	wait := float64(available.Sub(collected))
	if f.DelayFactor != 0 {
		wait *= f.DelayFactor
	}
	wait += float64(f.DelayAdd)
	if f.DelayJitter > 0 {
		wait += d.rand("jitter", id).Float64() * float64(f.DelayJitter)
	}
	at := collected.Add(time.Duration(wait))
	if at.Before(now) {
		at = now
	}
	return at.Truncate(time.Millisecond)
}

// offset is the constant error of a sensor's places, east and north.
func (d *Degrader) offset(f *Feed, name, sensor string) [2]float64 {
	if f.OffsetM.IsZero() && f.SensorOffsetM == 0 {
		return [2]float64{}
	}
	k := [2]string{name, sensor}
	o, ok := d.offsets[k]
	if !ok {
		o = [2]float64(f.OffsetM)
		if f.SensorOffsetM > 0 {
			r := d.rand("sensor", name, sensor)
			o[0] += f.SensorOffsetM * r.NormFloat64()
			o[1] += f.SensorOffsetM * r.NormFloat64()
		}
		o[0], o[1] = math.Round(o[0]*10)/10, math.Round(o[1]*10)/10
		d.offsets[k] = o
		d.fresh = append(d.fresh, feed.SensorOffset{Feed: name, Sensor: sensor, East: o[0], North: o[1]})
	}
	return o
}

// Offsets lists the constant errors of all sensors seen so far, by feed and
// sensor, and new says whether any were added since the last call.
func (d *Degrader) Offsets() (all []feed.SensorOffset, new bool) {
	new = len(d.fresh) > 0
	d.fresh = nil
	all = []feed.SensorOffset{}
	for k, o := range d.offsets {
		all = append(all, feed.SensorOffset{Feed: k[0], Sensor: k[1], East: o[0], North: o[1]})
	}
	slices.SortFunc(all, func(a, b feed.SensorOffset) int {
		if c := strings.Compare(a.Feed, b.Feed); c != 0 {
			return c
		}
		return strings.Compare(a.Sensor, b.Sensor)
	})
	return all, new
}

// Image settles what happens to an image before it is drawn: it may arrive later,
// be placed wrongly by shift (east and north, metres), or not arrive at all.
func (d *Degrader) Image(h *feed.Header, shift *[2]float64) bool {
	if d == nil {
		return true
	}
	f := &d.cfg.Imagery
	if d.lost(f, h.ID, h.Collected) {
		return false
	}
	o := d.offset(f, feed.Imagery, h.Sensor)
	shift[0], shift[1] = shift[0]+o[0], shift[1]+o[1]
	h.Available = d.arrives(f, h.ID, h.Collected, h.Available, h.Collected)
	return true
}

// Item applies all that is asked for to a file that a sensor made, at the moment
// now of the simulation; ok is false if the file is not delivered at all. Images
// are settled by Image, and the plans of collections are left alone.
func (d *Degrader) Item(it hifi.Item, now time.Time) (out hifi.Item, ok bool) {
	if d == nil {
		return it, true
	}
	name := it.Header.Feed
	f := d.cfg.feed(name)
	if f == nil || name == feed.Imagery {
		return it, true
	}
	id, collected := it.Header.ID, it.Header.Collected
	if d.lost(f, id, collected) {
		return it, false
	}
	var l *liar
	if name == feed.SelfReports && len(it.Entities) > 0 {
		l = d.liars[it.Entities[0]]
	}
	at := d.arrives(f, id, collected, it.Header.Available, now)
	off := d.offset(f, name, it.Header.Sensor)
	if f.ErrorM > 0 {
		r := d.rand("error", id)
		off[0] += f.ErrorM * r.NormFloat64()
		off[1] += f.ErrorM * r.NormFloat64()
	}
	sigma := f.SigmaFactor
	if sigma == 1 {
		sigma = 0
	}
	sharpen := f.Overconfidence
	if sharpen == 1 {
		sharpen = 0
	}
	var wrong *rand.Rand
	if f.Wrong > 0 && (name == feed.Classification || name == feed.Signals) {
		if r := d.rand("wrong", id); r.Float64() < f.Wrong {
			wrong = r
		}
	}
	var told []string
	if l != nil {
		// Which lies the report tells is known now, for the truth; the same
		// function changes the file when it is written.
		probe := feed.Report{Header: it.Header}
		told = l.falsify(&probe)
	}
	moved := at != it.Header.Available
	if !moved && off == [2]float64{} && sigma == 0 && sharpen == 0 && wrong == nil && len(told) == 0 {
		return it, true
	}
	it.Header.Available = at
	inner, entities := it.Data, it.Entities
	it.Data = func() ([]byte, error) {
		b, err := inner()
		if err != nil {
			return nil, err
		}
		return d.edit(name, b, edit{at: at, offset: off, sigma: sigma, sharpen: sharpen, wrong: wrong, liar: l, entities: entities})
	}
	if len(told) > 0 {
		it.Note = join(it.Note, strings.Join(told, " "))
	}
	return it, true
}

func join(a, b string) string {
	if a == "" {
		return b
	}
	return a + " " + b
}

// edit is what is to be changed in the content of one file.
type edit struct {
	at       time.Time
	offset   [2]float64
	sigma    float64 // factor, or 0
	sharpen  float64 // power, or 0
	wrong    *rand.Rand
	liar     *liar
	entities []string
}

func (d *Degrader) edit(name string, b []byte, e edit) ([]byte, error) {
	switch name {
	case feed.MTI:
		v := &feed.Detection{}
		if err := json.Unmarshal(b, v); err != nil {
			return nil, err
		}
		v.Available = e.at
		e.move(&v.Position)
		if e.sigma > 0 {
			e.scale(&v.Position)
			v.RangeSigma, v.CrossSigma, v.RateSigma = v.RangeSigma*e.sigma, v.CrossSigma*e.sigma, v.RateSigma*e.sigma
		}
		return mti.Encode(v), nil
	case feed.Signals:
		v := &feed.Signal{}
		if err := json.Unmarshal(b, v); err != nil {
			return nil, err
		}
		v.Available = e.at
		if v.Position != nil {
			e.move(v.Position)
			if e.sigma > 0 {
				e.scale(v.Position)
			}
		}
		for i := range v.Region {
			v.Region[i] = e.shift(v.Region[i])
		}
		if v.Bearing != nil {
			for i := range v.Bearing.Line {
				v.Bearing.Line[i] = e.shift(v.Bearing.Line[i])
			}
		}
		v.Emitters = sharpen(v.Emitters, e.sharpen)
		if e.wrong != nil && len(v.Emitters) > 0 {
			v.Emitters = confident(d.otherAnswer(v.Emitters[0].Name, e.wrong), v.Emitters, e.wrong)
		}
		return json.Marshal(v)
	case feed.Classification:
		v := &feed.Classified{}
		if err := json.Unmarshal(b, v); err != nil {
			return nil, err
		}
		v.Available = e.at
		e.move(&v.Position)
		if e.sigma > 0 {
			e.scale(&v.Position)
		}
		v.Classes = sharpen(v.Classes, e.sharpen)
		if e.wrong != nil && len(v.Classes) > 0 {
			truly := v.Classes[0].Name
			if len(e.entities) > 0 && d.classes[e.entities[0]] != "" {
				truly = d.classes[e.entities[0]]
			}
			v.Classes = confident(wrongClass(truly, e.wrong), v.Classes, e.wrong)
		}
		return json.Marshal(v)
	case feed.SelfReports:
		v := &feed.Report{}
		if err := json.Unmarshal(b, v); err != nil {
			return nil, err
		}
		v.Available = e.at
		if e.liar != nil {
			e.liar.falsify(v)
		}
		e.move(&v.Position)
		if e.sigma > 0 {
			e.scale(&v.Position)
		}
		return json.Marshal(v)
	}
	return nil, fmt.Errorf("cannot change a file of %s", name)
}

func (e *edit) move(p *feed.Position) {
	if e.offset == [2]float64{} {
		return
	}
	p.Lon, p.Lat = geo.Step(p.Lon, p.Lat, e.offset[0], e.offset[1])
	p.Lon, p.Lat = math.Round(p.Lon*1e7)/1e7, math.Round(p.Lat*1e7)/1e7
}

func (e *edit) shift(x [2]float64) [2]float64 {
	if e.offset == [2]float64{} {
		return x
	}
	lon, lat := geo.Step(x[0], x[1], e.offset[0], e.offset[1])
	return [2]float64{math.Round(lon*1e6) / 1e6, math.Round(lat*1e6) / 1e6}
}

func (e *edit) scale(p *feed.Position) {
	k := e.sigma * e.sigma
	for i := range p.Cov {
		p.Cov[i] *= k
	}
}

// sharpen raises probabilities to a power and makes them add up again: above 1,
// every answer is surer than the classifier had grounds to be.
func sharpen(g []feed.Guess, k float64) []feed.Guess {
	if k == 0 || len(g) == 0 {
		return g
	}
	top := 0.0
	for _, x := range g {
		top = max(top, x.Prob)
	}
	if top <= 0 {
		return g
	}
	sum := 0.0
	o := slices.Clone(g)
	for i := range o {
		o[i].Prob = math.Pow(o[i].Prob/top, k)
		sum += o[i].Prob
	}
	for i := range o {
		o[i].Prob = math.Round(o[i].Prob/sum*1000) / 1000
	}
	slices.SortStableFunc(o, byProb)
	return o
}

func byProb(a, b feed.Guess) int {
	switch {
	case a.Prob > b.Prob:
		return -1
	case a.Prob < b.Prob:
		return 1
	}
	return 0
}

// confident names a wrong answer with great sureness, and leaves a little for
// what was there before.
func confident(name string, was []feed.Guess, r *rand.Rand) []feed.Guess {
	p := 0.85 + 0.12*r.Float64()
	o := []feed.Guess{{Name: name, Prob: math.Round(p*1000) / 1000}}
	rest := 1 - p
	for _, x := range was {
		if x.Name != name && len(o) < 3 {
			q := math.Round(rest*0.7*1000) / 1000
			o = append(o, feed.Guess{Name: x.Name, Prob: q})
			rest -= q
		}
	}
	if len(o) > 1 {
		o[len(o)-1].Prob = math.Round((o[len(o)-1].Prob+rest)*1000) / 1000
	} else {
		o[0].Prob = 1
	}
	slices.SortStableFunc(o, byProb)
	return o
}

// otherAnswer is a kind of emitter other than the one named.
func (d *Degrader) otherAnswer(not string, r *rand.Rand) string {
	for {
		if a := d.answers[r.IntN(len(d.answers))]; a != not {
			return a
		}
	}
}
