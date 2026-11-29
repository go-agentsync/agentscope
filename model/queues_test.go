package model

import "testing"

func TestQueueRowLevel(t *testing.T) {
	w := []QueueWaiter{{Session: "a", Position: 1}}
	for name, c := range map[string]struct {
		r    QueueRow
		want Level
	}{
		"holder busy, someone waits": {QueueRow{HolderKnown: true, Waiters: w}, LevelGreen},
		"holder idle, someone waits": {QueueRow{HolderKnown: true, Idle: true, Waiters: w}, LevelRed},
		"holder idle, no one waits":  {QueueRow{HolderKnown: true, Idle: true}, LevelGreen},
		"holder unknown":             {QueueRow{Waiters: w}, LevelAmber},
		"holder unknown, idle flag":  {QueueRow{Idle: true, Waiters: w}, LevelAmber},
		"free resource with a line":  {QueueRow{HolderKnown: true, Holder: "", Waiters: w}, LevelGreen},
	} {
		if got := c.r.Level(); got != c.want {
			t.Errorf("%s: level %v, want %v", name, got, c.want)
		}
	}
}
