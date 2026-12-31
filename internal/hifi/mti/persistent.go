package mti

import (
	"context"
	"math"
	"time"

	"github.com/jmbrittain25/multi-int-sim/internal/geo"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi/world"
)

// Persistent, if Every is set, replaces the satellites by one notional radar
// that looks at every cell of the region once every Every, at the same height and
// angle and going slowly round it: to learn how often a radar has to look to
// keep hold of things. Everything else about a look is as from a satellite. It
// is not a model of any sensor that could do this over a large area.
type Persistent struct {
	Every    time.Duration `yaml:"every,omitempty"`
	Altitude float64       `yaml:"altitude_km,omitempty"` // of the radar; 0 means 1000
	Grazing  float64       `yaml:"grazing_deg,omitempty"` // of the radar as seen from a cell; 0 means 35
	// Circle is the time the radar takes to go once round a cell, so that what
	// moves across one line of sight is not hidden for ever. 0 means 30 minutes,
	// and a negative time keeps it south of the cell.
	Circle time.Duration `yaml:"circle,omitempty"`
}

const notionalName = "MTI-P01"

// persist looks at the cells that fall due in the second that starts at now,
// which lies t0 seconds after the start.
func (s *System) persist(ctx context.Context, t0 float64, now time.Time, states []world.State, emit hifi.Emit) error {
	every := s.cfg.Persistent.Every.Seconds()
	for i := range s.cells {
		c := &s.cells[i]
		// Cells take turns, spread evenly over the time between two looks.
		phase := math.Mod(float64(i)*0.6180339887498949, 1) * every
		for t := phase + math.Ceil((t0-phase)/every)*every; t < t0+1; t += every {
			at := now.Add(time.Duration(math.Floor((t-t0)*1000)) * time.Millisecond)
			pos, vel := s.notional(c, t)
			for m := range s.modes {
				if !c.use[m] {
					continue
				}
				d := s.pointFrom(pos, vel, notionalName, 0, job{v: view{cell: i}, mode: m}, at)
				d.ID = d.ID + "-" + itoa(i) + "-" + modeNames[m]
				if s.OnDwell != nil {
					s.OnDwell(d)
				}
				s.detect(d, states, now, emit)
				if err := ctx.Err(); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// notional is where the notional radar is and how it moves while it looks at a
// cell, t seconds after the start: at the set height and angle, going round the
// cell from the south, clockwise seen from above, as fast as a satellite in that
// orbit, so that it looks squarely across its path.
func (s *System) notional(c *cell, t float64) (pos, vel geo.Vec3) {
	h, g := s.cfg.Persistent.Altitude*1000, s.cfg.Persistent.Grazing*geo.Deg
	re := c.pos.Norm()
	// Where the line of sight at angle g above the ground reaches height h.
	dist := math.Sqrt((re+h)*(re+h)-re*re*math.Cos(g)*math.Cos(g)) - re*math.Sin(g)
	axes := geo.ENU(c.lon, c.lat)
	east, north, up := geo.Vec3(axes[0]), geo.Vec3(axes[1]), geo.Vec3(axes[2])
	bearing := math.Pi // of the radar as seen from the cell
	if circle := s.cfg.Persistent.Circle.Seconds(); circle > 0 {
		bearing += 2 * math.Pi * math.Mod(t/circle, 1)
	}
	sin, cos := math.Sincos(bearing)
	out := east.Scale(sin).Add(north.Scale(cos))    // from the cell towards the radar, on the ground
	along := east.Scale(cos).Add(north.Scale(-sin)) // square to that: the way it goes
	pos = c.pos.Add(out.Scale(dist * math.Cos(g))).Add(up.Scale(dist * math.Sin(g)))
	const mu = 3.986004418e14
	return pos, along.Scale(math.Sqrt(mu / (re + h)))
}
