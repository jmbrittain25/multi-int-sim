package looks

import (
	"bytes"
	"encoding/gob"
	"errors"
	"io"
	"testing"

	"github.com/jmbrittain25/multi-int-sim/internal/class"
	"github.com/jmbrittain25/multi-int-sim/internal/feed"
)

func TestWrite(t *testing.T) {
	var a, b bytes.Buffer
	if err := errors.Join(Write(t.Context(), &a, 1, 7), Write(t.Context(), &b, 1, 7)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Error("a second time gave other looks")
	}
	n := map[string]int{}
	for d := gob.NewDecoder(&a); ; {
		var l feed.LabelledLook
		if err := d.Decode(&l); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		if len(l.Sigma) == 0 || l.Bin <= 0 || l.Spread <= 0 || l.Side >= feed.Sides || l.Elevation >= feed.Elevations {
			t.Fatalf("an odd look: %+v", l)
		}
		n[l.Class]++
	}
	for _, c := range class.All {
		if n[c.ID] != feed.Sides*feed.Elevations*len(Bandwidths) {
			t.Errorf("%d looks at a %s", n[c.ID], c.ID)
		}
	}
}
