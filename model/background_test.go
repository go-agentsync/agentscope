package model

import "testing"

func TestBgRowLevel(t *testing.T) {
	for _, c := range []struct {
		row  BgRow
		want Level
	}{
		{BgRow{State: BgRunning}, LevelGreen},
		{BgRow{State: BgWaiting}, LevelGreen},
		{BgRow{State: BgFinished}, LevelGreen},
		{BgRow{State: BgStopped}, LevelGreen},
		{BgRow{State: BgUnknown}, LevelAmber},
		{BgRow{State: BgOrphaned}, LevelAmber},
		{BgRow{State: BgFailed}, LevelAmber},
		{BgRow{State: BgRunning, Why: BgLong}, LevelRed},
		{BgRow{State: BgFailed, Why: BgQuota}, LevelRed},
	} {
		if got := c.row.Level(); got != c.want {
			t.Errorf("%+v: %v, want %v", c.row, got, c.want)
		}
	}
}

func TestBackgroundLevelFollowsTheWorstRowAndTheCell(t *testing.T) {
	var nilView *Background
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("Level of a nil view crashed: %v", r)
			}
		}()
		if nilView.Level() != LevelGrey {
			t.Error("a view that was not built is grey")
		}
	}()
	measured := Cell{State: Measured}
	if got := (&Background{Cell: Cell{State: NotMeasured}}).Level(); got != LevelGrey {
		t.Fatalf("not measured: %v", got)
	}
	if got := (&Background{Cell: measured}).Level(); got != LevelGreen {
		t.Fatalf("no row: %v", got)
	}
	green := BgRow{State: BgRunning}
	amber := BgRow{State: BgUnknown}
	red := BgRow{State: BgRunning, Why: BgStuck}
	for _, c := range []struct {
		rows []BgRow
		want Level
	}{
		{[]BgRow{green}, LevelGreen},
		{[]BgRow{green, amber}, LevelAmber},
		{[]BgRow{amber, red}, LevelRed},
		{[]BgRow{red, amber}, LevelRed}, // an amber row after a red one does not lower it
		{[]BgRow{red, green}, LevelRed},
	} {
		if got := (&Background{Cell: measured, Rows: c.rows}).Level(); got != c.want {
			t.Errorf("%v: %v, want %v", c.rows, got, c.want)
		}
	}
	// A partial pass is amber even with nothing wrong.
	if got := (&Background{Cell: Cell{State: Partial}}).Level(); got != LevelAmber {
		t.Fatalf("partial: %v", got)
	}
	// The receiver is not changed.
	b := &Background{Cell: measured, Rows: []BgRow{red}}
	b.Level()
	if b.Cell.Alarm != 0 {
		t.Fatal("Level wrote into the cell")
	}
}
