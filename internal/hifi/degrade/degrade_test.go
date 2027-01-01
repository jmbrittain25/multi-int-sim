package degrade

import (
	"encoding/json"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/jmbrittain25/multi-int-sim/internal/feed"
	"github.com/jmbrittain25/multi-int-sim/internal/geo"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi/selfreport"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi/world"
)

var start = time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)

func env(t *testing.T) hifi.Env {
	t.Helper()
	cfg := world.Defaults()
	cfg.Seed, cfg.Start = 3, start
	w, err := world.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return hifi.Env{Seed: 3, Start: start, End: start.Add(48 * time.Hour), World: w}
}

// report makes the file of a self report of an entity at a moment.
func report(e *world.Entity, at, available time.Time) hifi.Item {
	rep := feed.Report{Header: feed.Header{ID: "rep-" + e.ID, Feed: feed.SelfReports, Collected: at, Available: available, Sensor: "AIS-x"},
		System: selfreport.AIS, Address: e.Address, Name: "SOME SHIP", Callsign: "ABC1", Type: selfreport.StatedAs(e.Class.ID), Domain: "maritime",
		Position: feed.FromENU(33.5, 34.2, 0, geo.Cov3{4, 0, 0, 4, 0, 1}), Speed: 5, Course: 90, Length: 100, Beam: 17}
	return hifi.Item{Header: rep.Header, Ext: "json", Entities: []string{e.ID}, Data: func() ([]byte, error) { return json.Marshal(rep) }}
}

func open(t *testing.T, it hifi.Item) feed.Report {
	t.Helper()
	b, err := it.Data()
	if err != nil {
		t.Fatal(err)
	}
	var r feed.Report
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestNothingAsked(t *testing.T) {
	d, err := New(env(t), Config{}, Lies{})
	if err != nil || d != nil {
		t.Fatalf("got %v, %v; want nothing", d, err)
	}
	// A nil degrader passes everything on unchanged.
	it := hifi.Item{Header: feed.Header{ID: "x", Feed: feed.MTI}}
	if got, ok := d.Item(it, start); !ok || got.Header != it.Header {
		t.Error("a nil degrader changed a file")
	}
	if !d.Image(&it.Header, &[2]float64{}) {
		t.Error("a nil degrader lost an image")
	}
}

func TestSettingsAreChecked(t *testing.T) {
	for name, c := range map[string]Config{
		"drop above one": {MTI: Feed{Drop: 2}},
		"negative delay": {Signals: Feed{DelayAdd: -time.Second}},
		"empty outage":   {Imagery: Feed{Outages: []Window{{From: time.Hour, To: time.Hour}}}},
	} {
		if err := Check(c, Lies{}); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if err := Check(Config{}, Lies{FalseType: -1}); err == nil {
		t.Error("a negative share of liars was accepted")
	}
}

func TestLossesAndLateness(t *testing.T) {
	e := env(t)
	d, err := New(e, Config{
		MTI:         Feed{Outages: []Window{{From: time.Hour, To: 2 * time.Hour}}, Drop: 0.3},
		Signals:     Feed{Off: true},
		SelfReports: Feed{DelayFactor: 4, DelayAdd: time.Minute},
	}, Lies{})
	if err != nil {
		t.Fatal(err)
	}
	mtiAt := func(id string, at time.Time) bool {
		_, ok := d.Item(hifi.Item{Header: feed.Header{ID: id, Feed: feed.MTI, Collected: at, Available: at.Add(4 * time.Second)}}, at)
		return ok
	}
	kept := 0
	for i := range 1000 {
		if mtiAt("mti-"+string(rune('a'+i%26))+string(rune('a'+i/26%26))+string(rune('a'+i/676)), start.Add(time.Minute)) {
			kept++
		}
	}
	if kept < 620 || kept > 780 {
		t.Errorf("kept %d of 1000 with a drop of 0.3", kept)
	}
	if mtiAt("in-outage", start.Add(90*time.Minute)) {
		t.Error("a file collected in an outage arrived")
	}
	if !mtiAt("zz-after", start.Add(2*time.Hour)) && !mtiAt("zz-after2", start.Add(2*time.Hour)) {
		t.Error("no file arrives after the outage")
	}
	if _, ok := d.Item(hifi.Item{Header: feed.Header{ID: "s", Feed: feed.Signals, Collected: start}}, start); ok {
		t.Error("a feed that is off delivered")
	}
	es := e.World.Entities()
	it, ok := d.Item(report(&es[0], start, start.Add(10*time.Minute)), start)
	if !ok {
		t.Fatal("lost")
	}
	want := start.Add(41 * time.Minute)
	if !it.Header.Available.Equal(want) {
		t.Errorf("available %v, want %v", it.Header.Available, want)
	}
	if r := open(t, it); !r.Available.Equal(want) {
		t.Errorf("the file says %v, want %v", r.Available, want)
	}
	// A shorter delay never puts a file before the moment it is made.
	d2, _ := New(e, Config{SelfReports: Feed{DelayFactor: 1e-9}}, Lies{})
	now := start.Add(5 * time.Minute)
	it, _ = d2.Item(report(&es[0], start, start.Add(10*time.Minute)), now)
	if it.Header.Available.Before(now) {
		t.Errorf("available %v is before it was made at %v", it.Header.Available, now)
	}
}

func TestErrorsAndOffsets(t *testing.T) {
	e := env(t)
	es := e.World.Entities()
	d, err := New(e, Config{SelfReports: Feed{OffsetM: Pair{300, -400}, SigmaFactor: 0.5}}, Lies{})
	if err != nil {
		t.Fatal(err)
	}
	it, _ := d.Item(report(&es[0], start, start.Add(time.Minute)), start)
	r := open(t, it)
	east, north := geo.Offset(33.5, 34.2, r.Position.Lon, r.Position.Lat)
	if math.Abs(east-300) > 1 || math.Abs(north+400) > 1 {
		t.Errorf("moved by %.1f, %.1f, want 300, -400", east, north)
	}
	if was, is := feed.FromENU(33.5, 34.2, 0, geo.Cov3{4, 0, 0, 4, 0, 1}).Cov, r.Position.Cov; math.Abs(is[0]-was[0]/4) > 1e-6 {
		t.Errorf("stated covariance %v, want a quarter of %v", is, was)
	}
	got, _ := d.Offsets()
	if len(got) != 1 || got[0].Sensor != "AIS-x" || got[0].East != 300 || got[0].North != -400 {
		t.Errorf("offsets for the truth: %+v", got)
	}

	// Each sensor has its own error, the same each time.
	d2, _ := New(e, Config{SelfReports: Feed{SensorOffsetM: 500}}, Lies{})
	d3, _ := New(e, Config{SelfReports: Feed{SensorOffsetM: 500}}, Lies{})
	f := &d2.cfg.SelfReports
	a, b := d2.offset(f, feed.SelfReports, "one"), d2.offset(f, feed.SelfReports, "two")
	if a == b || a != d3.offset(f, feed.SelfReports, "one") {
		t.Errorf("sensor offsets %v %v", a, b)
	}
}

func TestOverconfidenceAndWrong(t *testing.T) {
	g := []feed.Guess{{Name: "car", Prob: 0.5}, {Name: "pickup", Prob: 0.3}, {Name: "bus", Prob: 0.2}}
	s := sharpen(g, 3)
	sum := 0.0
	for _, x := range s {
		sum += x.Prob
	}
	if s[0].Name != "car" || s[0].Prob < 0.7 || math.Abs(sum-1) > 0.01 {
		t.Errorf("sharpened to %+v", s)
	}
	e := env(t)
	d, _ := New(e, Config{Classification: Feed{Wrong: 1}}, Lies{})
	it := hifi.Item{Header: feed.Header{ID: "cls-1", Feed: feed.Classification, Collected: start, Available: start.Add(time.Hour)}, Ext: "json",
		Entities: []string{e.World.Entities()[0].ID},
		Data: func() ([]byte, error) {
			return json.Marshal(feed.Classified{Classes: []feed.Guess{{Name: e.World.Entities()[0].Class.ID, Prob: 0.6}}})
		}}
	out, _ := d.Item(it, start)
	b, err := out.Data()
	if err != nil {
		t.Fatal(err)
	}
	var c feed.Classified
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if c.Classes[0].Name == e.World.Entities()[0].Class.ID || c.Classes[0].Prob < 0.85 {
		t.Errorf("not confidently wrong: %+v", c.Classes)
	}
}

func TestLiesAreAssignedAndTold(t *testing.T) {
	e := env(t)
	lies := Lies{FalsePosition: 0.1, CopiedID: 0.1, IDChange: 0.1, FalseType: 0.1}
	d, err := New(e, Config{}, lies)
	if err != nil {
		t.Fatal(err)
	}
	all := d.Lies()
	count := map[string]int{}
	for _, l := range all {
		count[l.Kind]++
	}
	reporters := 0
	for i := range e.World.Entities() {
		if selfreport.PolicyOf(e.Seed, &e.World.Entities()[i]).Share != selfreport.Never {
			reporters++
		}
	}
	for _, k := range []string{feed.FalsePosition, feed.CopiedID, feed.IDChange, feed.FalseType} {
		share := float64(count[k]) / float64(reporters)
		// Those that copy do not also change, and cars state no kind to lie about.
		if share < 0.06 || share > 0.13 {
			t.Errorf("%s: share %.3f of %d reporters, want 0.1", k, share, reporters)
		}
	}
	// The same settings give the same lies, and more of one kind does not change who tells another.
	d2, _ := New(e, Config{}, lies)
	if !slices.Equal(all, d2.Lies()) {
		t.Error("lies differ between runs of the same settings")
	}
	d3, _ := New(e, Config{}, Lies{FalseType: 0.1})
	for _, l := range d3.Lies() {
		if !slices.ContainsFunc(all, func(o feed.Lie) bool { return o.Entity == l.Entity && o.Kind == l.Kind && o.Type == l.Type }) {
			t.Fatalf("false type of %s changes with other lies: %+v", l.Entity, l)
		}
	}
	// Copies take the address of an entity that reports.
	byID := map[string]*world.Entity{}
	for i := range e.World.Entities() {
		byID[e.World.Entities()[i].ID] = &e.World.Entities()[i]
	}
	seen := map[string]bool{}
	for _, l := range all {
		switch l.Kind {
		case feed.CopiedID:
			v := byID[l.Victim]
			if v == nil || v.Address != l.Address || l.Address == l.Own {
				t.Fatalf("copy %+v", l)
			}
		case feed.IDChange:
			if l.Address == l.Own || seen[l.Address] {
				t.Fatalf("change %+v", l)
			}
			seen[l.Address] = true
		}
	}

	// A liar's report says the false things only from the moment the lie begins.
	for _, l := range all {
		en := byID[l.Entity]
		before, after := l.From.Add(-time.Minute), l.From.Add(time.Minute)
		it, _ := d.Item(report(en, before, before.Add(time.Minute)), before)
		if r := open(t, it); l.Kind != feed.FalseType && r.Address != en.Address && !otherBegun(all, l, before) {
			t.Errorf("%s tells before it begins: %s", l.Entity, r.Address)
		}
		it, _ = d.Item(report(en, after, after.Add(time.Minute)), after)
		r := open(t, it)
		switch l.Kind {
		case feed.CopiedID, feed.IDChange:
			if r.Address != l.Address {
				t.Errorf("%s %s: address %s, want %s", l.Entity, l.Kind, r.Address, l.Address)
			}
		case feed.FalseType:
			if r.Type != l.Type {
				t.Errorf("%s: type %s, want %s", l.Entity, r.Type, l.Type)
			}
		case feed.FalsePosition:
			east, north := geo.Offset(33.5, 34.2, r.Position.Lon, r.Position.Lat)
			if math.Abs(east-l.East) > 2 || math.Abs(north-l.North) > 2 {
				t.Errorf("%s: moved %.0f %.0f, want %.0f %.0f", l.Entity, east, north, l.East, l.North)
			}
		}
		if len(it.Note) == 0 {
			t.Errorf("%s %s: the truth does not hear of it", l.Entity, l.Kind)
		}
	}
}

func otherBegun(all []feed.Lie, l feed.Lie, at time.Time) bool {
	return slices.ContainsFunc(all, func(o feed.Lie) bool { return o.Entity == l.Entity && o.Kind != l.Kind && !at.Before(o.From) })
}
