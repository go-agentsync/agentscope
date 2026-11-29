package ui

import (
	"testing"
	"time"

	"github.com/go-widgets/toolkit"
)

// SetZone reaches every time-series chart of the scene, and nil gives them back
// to time.Local.
func TestSetZoneReachesEveryChart(t *testing.T) {
	s := NewScene(1280, 800)
	charts := func() []*toolkit.TimeSeriesChart {
		return []*toolkit.TimeSeriesChart{s.official, s.cum, s.weekPct, s.gRec}
	}
	z := time.FixedZone("X", 3600)
	s.SetZone(z)
	for i, c := range charts() {
		if c.Location != z {
			t.Errorf("chart %d: Location = %v, want %v", i, c.Location, z)
		}
	}
	s.SetZone(nil)
	for i, c := range charts() {
		if c.Location != nil {
			t.Errorf("chart %d: Location = %v after SetZone(nil), want nil", i, c.Location)
		}
	}
}
