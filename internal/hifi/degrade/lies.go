package degrade

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/jmbrittain25/multi-int-sim/internal/class"
	"github.com/jmbrittain25/multi-int-sim/internal/feed"
	"github.com/jmbrittain25/multi-int-sim/internal/geo"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi/selfreport"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi/world"
	"github.com/jmbrittain25/multi-int-sim/internal/wire"
)

// liar is what one entity says instead of the truth. A nil part is not told.
type liar struct {
	falsePosition, copied, idChange, falseType *feed.Lie

	// What is sent as the address, name and dimensions when a part is told.
	name, callsign string
	kind           string
	length, beam   float64
}

// The kinds that each system states and the lengths, in metres, that go with them.
var claims = map[string][]struct {
	kind   string
	length float64
}{
	selfreport.AIS:   {{"Cargo", 180}, {"Tanker", 190}, {"Passenger", 130}, {"Fishing", 25}, {"Pleasure craft", 12}, {"Law enforcement", 45}},
	selfreport.ADSB:  {{"Light (A1)", 9}, {"Small (A2)", 20}, {"Large (A3)", 38}, {"Heavy (A5)", 64}, {"Rotorcraft (A7)", 15}},
	selfreport.FLEET: {{"Light goods vehicle", 5.5}, {"Truck", 16}, {"Bus", 12}},
}

var (
	adjectives = []string{"Pale", "Keen", "Bright", "Still", "Grand", "Rapid", "Swift", "Mild", "Stout", "North", "South", "Upper"}
	nouns      = []string{"Lantern", "Harbour", "Falcon", "Marlin", "Ridge", "Meadow", "Cobalt", "Summit", "Orchard", "Beacon", "Gull", "Current"}
)

// pick decides, for one entity and one way to lie, with a random source that
// depends on nothing else.
func (d *Degrader) assign(env hifi.Env) {
	es := env.World.Entities()
	type reporter struct {
		e *world.Entity
		p selfreport.Policy
	}
	var all []reporter
	taken := map[string]bool{}
	for i := range es {
		taken[es[i].Address] = true
		if p := selfreport.PolicyOf(env.Seed, &es[i]); p.Share != selfreport.Never {
			all = append(all, reporter{&es[i], p})
		}
	}
	span := env.End.Sub(env.Start) - d.lies.From
	begin := func(kind, id string) time.Time {
		r := d.rand("lie-from", kind, id)
		return env.Start.Add(d.lies.From + time.Duration(r.Float64()*float64(max(span, 0))/4)).Truncate(time.Second)
	}
	does := func(kind, id string, share float64) bool {
		return share > 0 && d.rand("lie", kind, id).Float64() < share
	}
	get := func(e *world.Entity) *liar {
		l := d.liars[e.ID]
		if l == nil {
			l = &liar{}
			d.liars[e.ID] = l
		}
		return l
	}
	states := env.World.States()
	// Those who copy an address decide first: an entity does not both copy and
	// change.
	copiers := map[string]bool{}
	for _, x := range all {
		if does(feed.CopiedID, x.e.ID, d.lies.CopiedID) {
			copiers[x.e.ID] = true
		}
	}
	changers := map[string]bool{}
	for _, x := range all {
		if !copiers[x.e.ID] && does(feed.IDChange, x.e.ID, d.lies.IDChange) {
			changers[x.e.ID] = true
		}
	}
	for _, x := range all {
		e := x.e
		if copiers[e.ID] {
			// The address of another of the same system that reports steadily and
			// keeps its own, so that two are heard with it.
			var victims []*world.Entity
			for _, v := range all {
				if v.e != e && v.p.System == x.p.System && v.p.Share == selfreport.Always && !copiers[v.e.ID] && !changers[v.e.ID] {
					victims = append(victims, v.e)
				}
			}
			if len(victims) > 0 {
				v := victims[d.rand("lie-victim", e.ID).IntN(len(victims))]
				l := get(e)
				l.copied = &feed.Lie{Entity: e.ID, Kind: feed.CopiedID, From: begin(feed.CopiedID, e.ID), Address: v.Address, Own: e.Address, Victim: v.ID}
				l.name, l.callsign = v.Name, v.Callsign
			}
		}
		if changers[e.ID] {
			r := d.rand("lie-newaddr", e.ID)
			address := d.newAddress(x.p.System, e.Address, r, taken)
			l := get(e)
			l.idChange = &feed.Lie{Entity: e.ID, Kind: feed.IDChange, From: begin(feed.IDChange, e.ID), Address: address, Own: e.Address}
			l.name = strings.ToUpper(adjectives[r.IntN(len(adjectives))] + " " + nouns[r.IntN(len(nouns))])
			if x.p.System == selfreport.ADSB {
				l.name, l.callsign = "", fmt.Sprintf("QZX%d", 100+r.IntN(8900))
			} else {
				l.callsign = fmt.Sprintf("%c%c%c%d", 'A'+r.IntN(26), 'A'+r.IntN(26), 'A'+r.IntN(26), r.IntN(10))
			}
		}
		// Only those that state a kind at all can state a false one.
		if true_ := selfreport.StatedAs(e.Class.ID); true_ != "" && does(feed.FalseType, e.ID, d.lies.FalseType) {
			options := claims[x.p.System]
			r := d.rand("lie-type", e.ID)
			var other []int
			for i, o := range options {
				if o.kind != true_ {
					other = append(other, i)
				}
			}
			if len(other) > 0 {
				o := options[other[r.IntN(len(other))]]
				l := get(e)
				l.falseType = &feed.Lie{Entity: e.ID, Kind: feed.FalseType, From: begin(feed.FalseType, e.ID), Address: e.Address, Own: e.Address, Type: o.kind}
				l.kind = o.kind
				// Half of them enter dimensions that go with the claim.
				if r.Float64() < 0.5 {
					l.length = math.Round(o.length * (0.8 + 0.4*r.Float64()))
					l.beam = math.Round(l.length * 0.17)
				}
			}
		}
		if does(feed.FalsePosition, e.ID, d.lies.FalsePosition) {
			r := d.rand("lie-offset", e.ID)
			lo, hi := d.lies.OffsetKm[0], d.lies.OffsetKm[1]
			dist := (lo + (hi-lo)*r.Float64()) * 1000
			// A false place of a ship should be at sea and of a vehicle on land, or
			// the coast would give it away at once. Aircraft can be anywhere.
			st := &states[e.Num]
			var east, north float64
			for try := range 24 {
				s, c := math.Sincos(2 * math.Pi * r.Float64())
				east, north = dist*s, dist*c
				lon, lat := geo.Step(st.Lon, st.Lat, east, north)
				if e.Class.Kind == wire.Air || try == 23 || world.IsWater(lon, lat) == (e.Class.Kind == wire.Maritime) {
					break
				}
			}
			l := get(e)
			l.falsePosition = &feed.Lie{Entity: e.ID, Kind: feed.FalsePosition, From: begin(feed.FalsePosition, e.ID), Address: e.Address, Own: e.Address, East: math.Round(east), North: math.Round(north)}
		}
	}
	// What an entity says once it has changed or copied is what its other lies
	// are told with.
	for _, l := range d.liars {
		now := ""
		switch {
		case l.copied != nil:
			now = l.copied.Address
		case l.idChange != nil:
			now = l.idChange.Address
		}
		if now != "" {
			for _, p := range []*feed.Lie{l.falsePosition, l.falseType} {
				if p != nil {
					p.Address = now
				}
			}
		}
	}
}

// newAddress makes one in the form of the old, of the same country block, that
// no one else has.
func (d *Degrader) newAddress(system, old string, r *rand.Rand, taken map[string]bool) string {
	for {
		var a string
		switch system {
		case selfreport.AIS:
			a = old[:min(3, len(old))] + fmt.Sprintf("%06d", r.IntN(1000000))
		case selfreport.ADSB:
			var v uint32
			fmt.Sscanf(old, "%X", &v)
			a = fmt.Sprintf("%06X", v&^uint32(0x7ff)+r.Uint32N(2048))
		default:
			a = fmt.Sprintf("%015d", 350000000000000+r.Int64N(1e12))
		}
		if !taken[a] {
			taken[a] = true
			return a
		}
	}
}

// Lies lists what is false in the reports of this run, for the truth, ordered by
// entity and kind.
func (d *Degrader) Lies() []feed.Lie {
	o := []feed.Lie{}
	for _, l := range d.liars {
		for _, p := range []*feed.Lie{l.falsePosition, l.copied, l.idChange, l.falseType} {
			if p != nil {
				o = append(o, *p)
			}
		}
	}
	slices.SortFunc(o, func(a, b feed.Lie) int {
		if c := strings.Compare(a.Entity, b.Entity); c != 0 {
			return c
		}
		return strings.Compare(a.Kind, b.Kind)
	})
	return o
}

// falsify rewrites a report that its entity sends at its moment of collection,
// and says which lies it now tells.
func (l *liar) falsify(rep *feed.Report) []string {
	var told []string
	tells := func(p *feed.Lie) bool {
		if p == nil || rep.Collected.Before(p.From) {
			return false
		}
		told = append(told, "lie:"+p.Kind)
		return true
	}
	swap := func(address, name, callsign string) {
		rep.Address = address
		if rep.Name != "" {
			rep.Name = strings.ToUpper(name)
		}
		if rep.Callsign != "" && callsign != "" {
			rep.Callsign = strings.ToUpper(callsign)
		}
	}
	if tells(l.copied) {
		swap(l.copied.Address, l.name, l.callsign)
	}
	if tells(l.idChange) {
		swap(l.idChange.Address, l.name, l.callsign)
	}
	if tells(l.falseType) && rep.Type != "" {
		rep.Type = l.kind
		if l.length > 0 && rep.Length > 0 {
			rep.Length, rep.Beam = l.length, l.beam
		}
	}
	if tells(l.falsePosition) {
		p := &rep.Position
		p.Lon, p.Lat = geo.Step(p.Lon, p.Lat, l.falsePosition.East, l.falsePosition.North)
		p.Lon, p.Lat = math.Round(p.Lon*1e7)/1e7, math.Round(p.Lat*1e7)/1e7
	}
	return told
}

// wrongClass is a class that someone might confidently name instead of the true
// one: of the same domain and of about its size if there is one.
func wrongClass(true_ string, r *rand.Rand) string {
	var near, same []string
	c := class.Get(true_)
	for i := range class.All {
		x := &class.All[i]
		if x.ID == true_ {
			continue
		}
		if c != nil && x.Kind == c.Kind {
			same = append(same, x.ID)
			if x.Length > c.Length/2 && x.Length < c.Length*2 {
				near = append(near, x.ID)
			}
		}
	}
	for _, list := range [][]string{near, same} {
		if len(list) > 0 {
			return list[r.IntN(len(list))]
		}
	}
	return class.All[r.IntN(len(class.All))].ID
}
