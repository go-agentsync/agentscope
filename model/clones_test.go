package model

import "testing"

func TestCloneRowLevel(t *testing.T) {
	for _, c := range []struct {
		name string
		row  CloneRow
		want Level
	}{
		{"current", CloneRow{Verdict: CloneCurrent}, LevelGreen},
		{"orphan", CloneRow{Verdict: CloneOrphan}, LevelRed},
		{"credential", CloneRow{Verdict: CloneCurrent, Credential: true}, LevelRed},
		{"ahead", CloneRow{Verdict: CloneCurrent, Ahead: 2}, LevelRed},
		{"ahead and dirty", CloneRow{Verdict: CloneDirty, Ahead: 1}, LevelRed},
		{"dirty", CloneRow{Verdict: CloneDirty}, LevelAmber},
		{"behind", CloneRow{Verdict: CloneBehind, Behind: 3}, LevelAmber},
		{"stale", CloneRow{Verdict: CloneStale}, LevelAmber},
		{"unknown", CloneRow{Verdict: CloneUnknown}, LevelAmber},
		{"no upstream", CloneRow{Verdict: CloneCurrent, NoUpstream: true}, LevelAmber},
	} {
		if got := c.row.Level(); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestClonesLevelFollowsTheOneRuleOfTheTab(t *testing.T) {
	measured := Cell{State: Measured}
	var none *Clones
	for _, c := range []struct {
		name string
		v    *Clones
		want Level
	}{
		{"nil is grey, not green", none, LevelGrey},
		{"not measured", &Clones{Cell: Cell{State: NotMeasured, Reason: "x"}}, LevelGrey},
		{"all current", &Clones{Cell: measured, Total: 3, Current: 3}, LevelGreen},
		{"one dirty", &Clones{Cell: measured, Total: 3, Current: 2, Dirty: 1}, LevelAmber},
		{"no upstream", &Clones{Cell: measured, Total: 3, Current: 3, NoUpstream: 1}, LevelAmber},
		{"ahead", &Clones{Cell: measured, Total: 3, Current: 3, Ahead: 1}, LevelRed},
		{"orphan", &Clones{Cell: measured, Total: 3, Current: 2, Orphan: 1}, LevelRed},
		{"credential", &Clones{Cell: measured, Total: 3, Current: 3, Credentials: 1}, LevelRed},
		{"partial is never green", &Clones{Cell: Cell{State: Partial}, Total: 3, Current: 3}, LevelAmber},
		{"partial with ahead stays red", &Clones{Cell: Cell{State: Partial}, Total: 3, Current: 3, Ahead: 1}, LevelRed},
	} {
		if got := c.v.Level(); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestClonesUnreadCountsWhatTheScanCouldNotJudge(t *testing.T) {
	if got := (&Clones{TimedOut: 2, Escaped: 1, Failed: 4}).Unread(); got != 7 {
		t.Errorf("%d", got)
	}
}
