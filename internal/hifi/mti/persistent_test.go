package mti

import (
	"math"
	"testing"
	"time"

	"github.com/jmbrittain25/multi-int-sim/internal/feed"
	"github.com/jmbrittain25/multi-int-sim/internal/geo"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi/world"
)

// A notional radar looks at each cell every so often from the set geometry,
// and finds most of what moves, with places that match their covariance.
func TestPersistentRadar(t *testing.T) {
	const every = 20 * time.Second
	region := [][2]float64{{32.6, 34.4}, {33.8, 34.4}, {33.8, 35.2}, {32.6, 35.2}}
	s, w := newSystem(t, 1, func(c *Config) {
		c.Region = region
		c.Persistent = Persistent{Every: every}
	})
	if n := len(s.Satellites()); n != 0 {
		t.Errorf("%d satellites beside the notional radar", n)
	}
	looks := map[string][]float64{} // by cell and mode, when it looked
	from := map[string][]float64{}  // and from which side: degrees from north
	s.OnDwell = func(d *Dwell) {
		k := modeNames[d.Mode] + " " + itoa(d.cellNum)
		looks[k] = append(looks[k], d.Mid.Sub(start).Seconds())
		lon, lat, _ := geo.FromECEF(d.truth.pos)
		east, north := geo.Offset(d.Lon, d.Lat, lon, lat)
		from[k] = append(from[k], math.Mod(math.Atan2(east, north)/geo.Deg+360, 360))
		if math.Abs(d.Grazing-35) > 1 {
			t.Fatalf("grazing %.1f", d.Grazing)
		}
	}
	found, inCovariance := 0, 0
	collect(t, s, w, 120, func(it hifi.Item, d *feed.Detection, truth []world.State) {
		if len(truth) != 1 || d.Sensor != notionalName {
			return
		}
		found++
		east, north := geo.Offset(d.Position.Lon, d.Position.Lat, truth[0].Lon, truth[0].Lat)
		c := d.Position.ENU()
		det := c[0]*c[3] - c[1]*c[1]
		if (east*east*c[3]-2*east*north*c[1]+north*north*c[0])/det < 5.99 {
			inCovariance++
		}
	})
	for k, at := range looks {
		if len(at) != 6 && len(at) != 5 {
			t.Errorf("%s: %d looks in two minutes, every %v", k, len(at), every)
		}
		for i := 1; i < len(at); i++ {
			if gap := at[i] - at[i-1]; math.Abs(gap-every.Seconds()) > 1 {
				t.Errorf("%s: a gap of %.1f s", k, gap)
			}
			// Once round the cell in 30 minutes is 0.2 degrees a second.
			if turn := math.Mod(from[k][i]-from[k][i-1]+360, 360); math.Abs(turn-0.2*(at[i]-at[i-1])) > 0.5 {
				t.Errorf("%s: turned %.1f degrees in %.1f s", k, turn, at[i]-at[i-1])
			}
		}
	}
	if len(looks) == 0 || found < 100 {
		t.Fatalf("%d cells looked at, %d detections of things", len(looks), found)
	}
	if share := float64(inCovariance) / float64(found); share < 0.85 {
		t.Errorf("%.0f %% of places within their 95 %% ellipse", 100*share)
	}
	t.Logf("%d cells and modes, %d detections of things, %.0f %% within their ellipse", len(looks), found, 100*float64(inCovariance)/float64(found))
}
