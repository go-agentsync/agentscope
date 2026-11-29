package usage

import (
	"testing"
	"time"
)

func TestEventsComeOldestFirstWhateverTheirOrderInTheTranscript(t *testing.T) {
	root := t.TempDir()
	at := now.Add(-time.Hour)
	write(t, root, "p/s.jsonl",
		refusal(at.Add(20*time.Minute), "t3", bashRefusal),
		refusal(at, "t1", bashRefusal),
		refusal(at.Add(10*time.Minute), "t2", bashRefusal),
		refusal(at.Add(5*time.Minute), "t4", bashRefusal),
	)
	evs := scanned(t, root).Events()
	if len(evs) != 4 {
		t.Fatalf("%+v", evs)
	}
	for i := 1; i < len(evs); i++ {
		if evs[i-1].T > evs[i].T {
			t.Fatalf("event %d is older than the one before it: %+v", i, evs)
		}
	}
}

func TestRefusalCountsComeOldestHourFirst(t *testing.T) {
	root := t.TempDir()
	at := now.Add(-5 * time.Hour)
	write(t, root, "p/s.jsonl",
		refusal(at.Add(3*time.Hour), "t1", bashRefusal),
		refusal(at, "t2", bashRefusal),
		refusal(at.Add(2*time.Hour), "t3", bashRefusal),
		refusal(at.Add(time.Hour), "t4", bashRefusal),
	)
	s := scanned(t, root)
	for i := 0; i < 30; i++ {
		c := s.Refusals()
		if len(c) != 4 {
			t.Fatalf("%+v", c)
		}
		for j := 1; j < len(c); j++ {
			if c[j-1].Hour >= c[j].Hour {
				t.Fatalf("round %d: %+v", i, c)
			}
		}
	}
}

func TestARefusalOlderThanTheKeptSpanIsNotCounted(t *testing.T) {
	root := t.TempDir()
	write(t, root, "p/s.jsonl",
		refusal(now.Add(-KeepRefusals-time.Hour), "t1", bashRefusal),
		refusal(now.Add(-time.Hour), "t2", bashRefusal),
	)
	var total int64
	for _, c := range scanned(t, root).Refusals() {
		total += c.N
	}
	if total != 1 {
		t.Fatalf("%d refusals counted, want only the recent one", total)
	}
}

func TestAHookWordsInANonResultItemAreNotARefusal(t *testing.T) {
	root := t.TempDir()
	at := now.Add(-time.Hour)
	line := `{"type":"user","timestamp":"` + at.UTC().Format(time.RFC3339Nano) + `","message":{"content":[{"type":"tool_result","content":"fine"},` +
		`{"type":"text","content":"PreToolUse:Bash hook error: Refused: a pipeline","is_error":true}]}}` + "\n"
	write(t, root, "p/s.jsonl", line)
	s := scanned(t, root)
	if len(s.Events()) != 0 || len(s.Refusals()) != 0 || len(s.Streaks()) != 0 {
		t.Fatalf("%+v %+v %+v", s.Events(), s.Refusals(), s.Streaks())
	}
}

func TestARefusalWithNoTimeIsNeitherCountedNorAStreak(t *testing.T) {
	root := t.TempDir()
	line := `{"type":"user","timestamp":"nonsense","message":{"content":[{"type":"tool_result","is_error":true,"content":"PreToolUse:Bash hook error: Refused: a pipeline"}]}}` + "\n"
	write(t, root, "p/s.jsonl", line)
	s := scanned(t, root)
	if len(s.Events()) != 0 || len(s.Refusals()) != 0 || len(s.Streaks()) != 0 {
		t.Fatalf("%+v %+v %+v", s.Events(), s.Refusals(), s.Streaks())
	}
}
