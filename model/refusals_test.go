package model

import "testing"

func TestRefusalRowLevel(t *testing.T) {
	if got := (RefusalRow{}).Level(); got != LevelGreen {
		t.Errorf("a calm row is %v", got)
	}
	for _, why := range []string{RefusalBurst, RefusalStuck} {
		if got := (RefusalRow{Why: why}).Level(); got != LevelRed {
			t.Errorf("%s is %v, want red", why, got)
		}
	}
}

func TestRefusalCheckDisagree(t *testing.T) {
	for name, c := range map[string]struct {
		c    RefusalCheck
		want bool
	}{
		"same":                 {RefusalCheck{Transcript: 2, Log: 2, State: LogOK}, false},
		"differ":               {RefusalCheck{Transcript: 2, Log: 3, State: LogOK}, true},
		"log absent, refusals": {RefusalCheck{Transcript: 2, State: LogAbsent}, true},
		"log absent, none":     {RefusalCheck{State: LogAbsent}, false},
		"log unreadable":       {RefusalCheck{Transcript: 2, Log: 0, State: LogUnreadable}, false},
		"log corrupt":          {RefusalCheck{Transcript: 2, Log: 1, State: LogCorrupt}, false},
	} {
		if got := c.c.Disagree(); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
