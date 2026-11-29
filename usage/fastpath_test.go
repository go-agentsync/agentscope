package usage

import (
	"testing"
	"time"
)

// Most transcript lines are no refusal; they must be turned away on a byte search,
// without decoding them. A line decoded to be refused costs allocations, so the
// allocation count is what holds the two fast paths.
func TestALineThatIsNoRefusalIsTurnedAwayWithoutDecoding(t *testing.T) {
	s := NewScanner(t.TempDir(), "")
	fs := &fileState{ses: "s"}
	at := now.UTC().Format(time.RFC3339Nano)
	for name, line := range map[string]string{
		"hook words, no tool result": `{"type":"user","timestamp":"` + at + `","message":{"content":"PreToolUse:Bash hook error: Refused: x"}}`,
		"a tool result, no hook":     `{"type":"user","timestamp":"` + at + `","message":{"content":[{"type":"tool_result","content":"fine"}]}}`,
	} {
		b := []byte(line)
		if s.foldRefusals(b, fs) {
			t.Fatalf("%s: read as a refusal", name)
		}
		if n := testing.AllocsPerRun(50, func() { s.foldRefusals(b, fs) }); n != 0 {
			t.Errorf("%s: %v allocations, the line was decoded", name, n)
		}
	}
}

func TestABlockingErrorWithNoTimeIsNotARefusal(t *testing.T) {
	s := NewScanner(t.TempDir(), "")
	fs := &fileState{ses: "s"}
	line := []byte(`{"type":"attachment","timestamp":"nonsense","attachment":{"blockingError":{"blockingError":"x","command":"c"}}}`)
	if s.foldBlock(line, fs) {
		t.Fatal("a refusal without a time was kept")
	}
}
