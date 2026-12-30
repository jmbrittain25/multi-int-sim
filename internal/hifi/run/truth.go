package run

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/jmbrittain25/multi-int-sim/internal/feed"
	"github.com/jmbrittain25/multi-int-sim/internal/geo"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi/selfreport"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi/world"
	"github.com/jmbrittain25/multi-int-sim/internal/objstore"
)

func catalogue(seed uint64, w *world.World) []feed.Entry {
	var out []feed.Entry
	for _, e := range w.Entities() {
		out = append(out, feed.Entry{ID: e.ID, Class: e.Class.ID, Title: e.Class.Title, Kind: e.Class.Kind.String(), Persona: string(e.Persona), Name: e.Name,
			Callsign: e.Callsign, Address: e.Address, Length: e.Length, Width: e.Width, Height: e.Height, Reports: selfreport.PolicyOf(seed, &e).String()})
	}
	return out
}

// truth writes what really happened in files of up to an hour of simulated or
// a minute of real time, named after their last moment.
type truth struct {
	store *objstore.Store
	run   string
	saved time.Time // everything up to here is in S3 already
	wall  time.Time
	st    []feed.StateRow
	ln    []feed.LinkRow
}

func newTruth(s *objstore.Store, run string) *truth {
	return &truth{store: s, run: run, wall: time.Now()}
}

type progress struct {
	Until time.Time `json:"until"`
}

func (t *truth) resume(ctx context.Context) error {
	b, err := t.store.Get(ctx, t.run+"/truth/progress.json")
	if objstore.IsMissing(err) {
		return nil
	}
	var p progress
	if err == nil {
		err = json.Unmarshal(b, &p)
	}
	t.saved = p.Until
	return err
}

func (t *truth) states(w *world.World) {
	now := w.Now()
	if !now.After(t.saved) && !t.saved.IsZero() {
		return
	}
	es, sites := w.Entities(), w.Sites()
	for i, s := range w.States() {
		if s.Away() {
			continue // outside the region, where it is not simulated
		}
		site := ""
		if s.Site >= 0 {
			site = sites[s.Site].ID
		}
		t.st = append(t.st, feed.StateRow{Object: es[i].ID, Kind: s.Domain.String(), T: now.UnixMilli(), Lon: s.Lon, Lat: s.Lat, Alt: float32(s.Alt),
			VE: float32(s.VE), VN: float32(s.VN), VU: float32(s.VU), Heading: float32(math.Mod(s.Heading/geo.Deg+720, 360)), Pitch: float32(s.Pitch / geo.Deg),
			Roll: float32(s.Roll / geo.Deg), Class: es[i].Class.ID, Phase: s.Phase, Site: site})
	}
}

// links is called for files made in the second that starts now: they are saved
// by the next save, whose moment is later.
func (t *truth) links(it hifi.Item) {
	h := it.Header
	add := func(e string) {
		t.ln = append(t.ln, feed.LinkRow{ID: h.ID, Feed: h.Feed, Entity: e, Note: it.Note, Collected: h.Collected.UnixMilli(), Available: h.Available.UnixMilli()})
	}
	for _, e := range it.Entities {
		add(e)
	}
	if len(it.Entities) == 0 {
		add("")
	}
}

func (t *truth) save(ctx context.Context, now time.Time, last bool) error {
	if !last && now.Unix()%3600 != 0 && (time.Since(t.wall) < time.Minute || now.Unix()%60 != 0) {
		return nil
	}
	t.wall = time.Now()
	if !now.After(t.saved) && !t.saved.IsZero() {
		t.st, t.ln = nil, nil // saved before the run was stopped
		return nil
	}
	name := now.UTC().Format("20060102T150405") + ".parquet"
	states, links := objstore.NewFile[feed.StateRow](), objstore.NewFile[feed.LinkRow]()
	for _, err := range []error{states.Write(t.st), links.Write(t.ln), states.Save(ctx, t.store, t.run+"/truth/states/"+name), links.Save(ctx, t.store, t.run+"/truth/links/"+name)} {
		if err != nil {
			return fmt.Errorf("writing the truth: %w", err)
		}
	}
	t.st, t.ln, t.saved = nil, nil, now
	return putJSON(ctx, t.store, t.run+"/truth/progress.json", progress{now})
}
