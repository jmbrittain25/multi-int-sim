// Package looks writes a catalogue of radar signatures from the model behind the
// simulated detections, for trackers to learn from.
package looks

import (
	"context"
	"encoding/gob"
	"io"
	"math"
	"math/rand/v2"

	"golang.org/x/sync/errgroup"

	"github.com/jmbrittain25/multi-int-sim/internal/class"
	"github.com/jmbrittain25/multi-int-sim/internal/feed"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi/signature"
)

// Bandwidths are those that the simulated radars use, roughly.
var Bandwidths = []float64{150e6, 300e6, 600e6}

const frequency = 9.8e9

// Write streams looks at made-up members of every class: so many for each side,
// elevation and bandwidth, in that order. None of the members is in a scenario.
func Write(ctx context.Context, w io.Writer, perPage int, seed uint64) error {
	out := gob.NewEncoder(w)
	for _, bw := range Bandwidths {
		// Classes are worked out side by side and written one after the other.
		done := make([]chan []feed.LabelledLook, len(class.All))
		g, gctx := errgroup.WithContext(ctx)
		slots := make(chan struct{}, 4)
		for c := range class.All {
			done[c] = make(chan []feed.LabelledLook, 1)
		}
		g.Go(func() error {
			for c := range class.All {
				select {
				case slots <- struct{}{}:
				case <-gctx.Done():
					return gctx.Err()
				}
				g.Go(func() error { done[c] <- of(c, bw, perPage, seed); return nil })
			}
			return nil
		})
		g.Go(func() error {
			for c := range class.All {
				select {
				case ls := <-done[c]:
					for i := range ls {
						if err := out.Encode(&ls[i]); err != nil {
							return err
						}
					}
					<-slots
				case <-gctx.Done():
					return gctx.Err()
				}
			}
			return nil
		})
		if err := g.Wait(); err != nil {
			return err
		}
	}
	return nil
}

func of(c int, bandwidth float64, perPage int, seed uint64) []feed.LabelledLook {
	r := rand.New(rand.NewPCG(seed, uint64(c)))
	id := class.All[c].ID
	o := make([]feed.LabelledLook, 0, feed.Elevations*feed.Sides*perPage)
	for e := range feed.Elevations {
		for a := range feed.Sides {
			for range perPage {
				az := math.Abs(float64(a)*5 + (r.Float64()-0.5)*7)
				if az > 180 {
					az = 360 - az
				}
				if r.IntN(2) == 0 {
					az = -az
				}
				el := (float64(e) + r.Float64()) * 15
				p := signature.For(id, r.Uint64()|1<<63).Profile(signature.Look{Az: az, El: el, Frequency: frequency, Bandwidth: bandwidth, Pol: "HH"}, "taylor35")
				o = append(o, feed.LabelledLook{Class: id, Side: a, Elevation: e, Az: az, El: el, Frequency: frequency, Bandwidth: bandwidth, Sigma: p.Sigma, Bin: p.Bin, Spread: p.Spread})
			}
		}
	}
	return o
}
