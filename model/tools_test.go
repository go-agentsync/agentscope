package model

import "testing"

func TestToolRowLevel(t *testing.T) {
	for name, c := range map[string]struct {
		r    ToolRow
		want Level
	}{
		"verified":         {ToolRow{Sum: SumVerified, Release: RelCurrent}, LevelGreen},
		"mismatch":         {ToolRow{Sum: SumMismatch}, LevelRed},
		"unverified":       {ToolRow{Sum: SumUnverified}, LevelRed},
		"nosum":            {ToolRow{Sum: SumNoSum, Release: RelBuiltLocally}, LevelAmber},
		"older toolchain":  {ToolRow{Sum: SumVerified, ToolchainBehind: true}, LevelAmber},
		"behind a release": {ToolRow{Sum: SumVerified, Release: RelBehind}, LevelAmber},
		"proxy unread":     {ToolRow{Sum: SumVerified, Release: RelNotMeasured}, LevelGreen},
		"not go":           {ToolRow{Sum: SumNotGo}, LevelGreen},
		"red beats amber":  {ToolRow{Sum: SumUnverified, ToolchainBehind: true, Release: RelBehind}, LevelRed},
		"mismatch, behind": {ToolRow{Sum: SumMismatch, Release: RelBehind}, LevelRed},
	} {
		if got := c.r.Level(); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestToolsLevel(t *testing.T) {
	var nilTools *Tools
	if nilTools.Level() != LevelGrey {
		t.Error("a view not built is grey")
	}
	ok := Cell{State: Measured}
	for name, c := range map[string]struct {
		t    Tools
		want Level
	}{
		"not measured":  {Tools{Cell: Cell{State: NotMeasured, Reason: "x"}, Mismatch: 1}, LevelGrey},
		"clean":         {Tools{Cell: ok, Verified: 9}, LevelGreen},
		"mismatch":      {Tools{Cell: ok, Verified: 9, Mismatch: 1}, LevelRed},
		"unverified":    {Tools{Cell: ok, Verified: 9, Unverified: 1}, LevelRed},
		"nosum":         {Tools{Cell: ok, Verified: 9, NoSum: 7}, LevelAmber},
		"toolchain":     {Tools{Cell: ok, ToolchainBehind: 1}, LevelAmber},
		"release":       {Tools{Cell: ok, ReleaseBehind: 1}, LevelAmber},
		"red and amber": {Tools{Cell: ok, NoSum: 7, Unverified: 1}, LevelRed},
		"partial":       {Tools{Cell: Cell{State: Partial}, Verified: 3}, LevelAmber},
	} {
		if got := c.t.Level(); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestToolsTotal(t *testing.T) {
	if got := (&Tools{Verified: 198, Unverified: 1, NoSum: 7, NotGo: 2, Mismatch: 3}).Total(); got != 211 {
		t.Errorf("total %d", got)
	}
}
