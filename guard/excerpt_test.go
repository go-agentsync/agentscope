package guard

import (
	"strings"
	"testing"
)

func TestExcerptCutsBeforeTheQuotedCommand(t *testing.T) {
	for _, body := range []string{
		"a pipeline: write a Go program; it matched `git grep x | head`",
		"a pipeline: write a Go program; It matched `git grep x | head`",
	} {
		if got := Excerpt(body, "/Users/me"); got != "a pipeline: write a Go program;" {
			t.Errorf("%q -> %q", body, got)
		}
	}
}

func TestExcerptRemovesATokenShapedString(t *testing.T) {
	tok := "ghp_" + strings.Repeat("a1B2", 9)
	got := Excerpt("use "+tok+" never", "")
	if strings.Contains(got, tok) || !strings.Contains(got, "use") {
		t.Fatalf("%q", got)
	}
}

func TestExcerptWritesHomeAsTildeAndCollapsesWhiteSpace(t *testing.T) {
	got := Excerpt("see  /Users/me/x\n\tand   /Users/me/y", "/Users/me")
	if got != "see ~/x and ~/y" {
		t.Fatalf("%q", got)
	}
	if got := Excerpt("see /Users/me/x", "/"); got != "see /Users/me/x" {
		t.Fatalf("a root home is never replaced: %q", got)
	}
}

func TestExcerptIsCappedAtTwoHundredRunes(t *testing.T) {
	got := Excerpt(strings.Repeat("é", 500), "")
	if r := []rune(got); len(r) != MaxExcerpt || r[len(r)-1] != '…' {
		t.Fatalf("%d runes", len(r))
	}
	if short := Excerpt("short", ""); short != "short" {
		t.Fatalf("%q", short)
	}
}

func TestExcerptReadsTheReasonOfAJSONDeny(t *testing.T) {
	body := `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"START with the stamp"}}`
	if got := Excerpt(body, ""); got != "START with the stamp" {
		t.Fatalf("%q", got)
	}
	// JSON without a reason, and braces that are not JSON, are kept as words.
	if got := Excerpt(`{"a":1}`, ""); got != `{"a":1}` {
		t.Fatalf("%q", got)
	}
	if got := Excerpt("{not json", ""); got != "{not json" {
		t.Fatalf("%q", got)
	}
}

func TestStopGateNamesTheProgramOfTheHook(t *testing.T) {
	for cmd, want := range map[string]string{
		"~/.local/bin/quotaclaim --x":       Quotaclaim,
		"/usr/bin/replystamp --hook":        Replystamp,
		"agentsync mem-verify":              Agentsync,
		"/opt/something-else":               Other,
		"":                                  Other,
		"   ":                               Other,
		"/home/u/.local/bin/mutsweep check": Mutsweep,
	} {
		if got := StopGate(cmd); got != want {
			t.Errorf("%q -> %q, want %q", cmd, got, want)
		}
	}
}
