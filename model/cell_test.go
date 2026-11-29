package model

import "testing"

// The colour rule: grey for nothing measured, amber at best for a partial
// measure unless its own alarm is red, green only for a whole quiet measure.
func TestCellLevel(t *testing.T) {
	for _, tc := range []struct {
		c    Cell
		want Level
	}{
		{Cell{State: NotMeasured}, LevelGrey},
		{Cell{State: NotMeasured, Alarm: LevelRed}, LevelGrey},
		{Cell{State: Partial}, LevelAmber},
		{Cell{State: Partial, Alarm: LevelAmber}, LevelAmber},
		{Cell{State: Partial, Alarm: LevelRed}, LevelRed},
		{Cell{State: Measured}, LevelGreen},
		{Cell{State: Measured, Alarm: LevelAmber}, LevelAmber},
		{Cell{State: Measured, Alarm: LevelRed}, LevelRed},
	} {
		if got := tc.c.Level(); got != tc.want {
			t.Errorf("%+v: level %v, want %v", tc.c, got, tc.want)
		}
	}
}
