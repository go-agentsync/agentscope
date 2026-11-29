package usage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-agentsync/agentscope/guard"
	"github.com/go-agentsync/agentscope/model"
)

// stopBlock is the transcript entry of a Stop hook's blocking error.
func stopBlock(at time.Time, command, text string) string {
	return fmt.Sprintf(`{"type":"attachment","timestamp":%q,"attachment":{"type":"hook_blocking_error","blockingError":{"blockingError":%q,"command":%q}}}`+"\n",
		at.UTC().Format(time.RFC3339Nano), text, command)
}

// toolOK is a tool result that no gate refused.
func toolOK(at time.Time) string {
	return fmt.Sprintf(`{"type":"user","timestamp":%q,"message":{"content":[{"type":"tool_result","content":"fine"}]}}`+"\n", at.UTC().Format(time.RFC3339Nano))
}

const denyJSON = `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"This turn's first text does not START with the local date and time"}}`

func scanned(t *testing.T, root string) *Scanner {
	t.Helper()
	s := NewScanner(filepath.Join(root, "projects"), "")
	s.home = "/Users/me"
	s.Refresh(now)
	return s
}

func TestEventsKeepWhoWasRefusedByWhomAndWithWhatWords(t *testing.T) {
	root := t.TempDir()
	at := now.Add(-time.Hour)
	write(t, root, "p/sess-a.jsonl",
		refusal(at, "t1", "PreToolUse:Bash hook error: Refused: a pipeline in /Users/me/x; it matched `ls | head`"),
		refusal(at.Add(time.Minute), "t2", denyJSON),
		stopBlock(at.Add(2*time.Minute), "~/.local/bin/quotaclaim --stop", "quota claim unmet"),
		refusal(at.Add(3*time.Minute), "t3", "1\tthe file says: PreToolUse:Bash hook error: Refused: x"),                                                     // a mention
		`{"type":"attachment","timestamp":"`+at.UTC().Format(time.RFC3339Nano)+`","attachment":{"blockingError":{"blockingError":"no command named"}}}`+"\n", // names no command
		`{"type":"attachment","timestamp":"nonsense","attachment":{"blockingError":{"blockingError":"x","command":"c"}}}`+"\n",
	)
	write(t, root, "p/sess-a/subagents/agent-1.jsonl", refusal(at, "t4", bashRefusal))
	s := scanned(t, root)
	evs := s.Events()
	if len(evs) != 4 {
		t.Fatalf("%d events: %+v", len(evs), evs)
	}
	for _, e := range evs {
		if e.Session != "sess-a" {
			t.Errorf("session %q: a subagent's refusal belongs to its session", e.Session)
		}
	}
	var gates []string
	for _, e := range evs {
		gates = append(gates, e.Gate)
	}
	for _, want := range []string{guard.GuardBash, guard.Replystamp, guard.Quotaclaim} {
		if !strings.Contains(strings.Join(gates, "|"), want) {
			t.Errorf("no %s in %v", want, gates)
		}
	}
	var pipeline guard.Event
	for _, e := range evs {
		if strings.Contains(e.Text, "a pipeline in") {
			pipeline = e
		}
	}
	if pipeline.Text != "Refused: a pipeline in ~/x;" {
		t.Fatalf("the gate's words only, home as ~: %q", pipeline.Text)
	}
}

func TestAStreakEndsAtATrulyOrdinaryToolResult(t *testing.T) {
	root := t.TempDir()
	at := now.Add(-5 * time.Minute)
	write(t, root, "p/s1.jsonl", refusal(at, "t1", bashRefusal), refusal(at.Add(time.Second), "t2", bashRefusal), refusal(at.Add(2*time.Second), "t3", bashRefusal))
	write(t, root, "p/s2.jsonl", refusal(at, "t1", bashRefusal), refusal(at, "t2", bashRefusal), toolOK(at.Add(time.Second)))
	write(t, root, "p/s3.jsonl", refusal(at, "t1", bashRefusal), refusal(at, "t2", "1\tthe file says: PreToolUse:Bash hook error: Refused: x"))
	s := scanned(t, root)
	st := s.Streaks()
	if len(st) != 1 || st[0].Session != "s1" || st[0].N != 3 || st[0].Last != at.Add(2*time.Second).Unix() {
		t.Fatalf("%+v", st)
	}
}

func TestEventsOlderThanTheWindowArePrunedAndTheCountIsBounded(t *testing.T) {
	root := t.TempDir()
	var lines []string
	for i := 0; i < maxEvents+5; i++ {
		lines = append(lines, refusal(now.Add(-time.Duration(i+1)*time.Second), fmt.Sprint("t", i), bashRefusal))
	}
	lines = append(lines, refusal(now.Add(-RefusalWindow-time.Hour), "old", bashRefusal))
	p := write(t, root, "p/a.jsonl", lines...)
	if err := os.Chtimes(p, now, now); err != nil {
		t.Fatal(err)
	}
	s := scanned(t, root)
	if got := len(s.Events()); got != maxEvents {
		t.Fatalf("%d events kept, want the bound %d", got, maxEvents)
	}
	// Later, what fell out of the window is dropped from the memory too.
	s.Refresh(now.Add(RefusalWindow + time.Second))
	if got := len(s.Events()); got >= maxEvents {
		t.Fatalf("%d events, none pruned", got)
	}
	s.Refresh(now.Add(RefusalWindow + 2*time.Hour))
	if got := len(s.Events()); got != 0 {
		t.Fatalf("%d events past the window", got)
	}
}

func TestALinkOutOfTheTranscriptTreeIsNotRead(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	at := now.Add(-time.Hour)
	target := filepath.Join(outside, "evil.jsonl")
	if err := os.WriteFile(target, []byte(refusal(at, "t1", bashRefusal)), 0o600); err != nil {
		t.Fatal(err)
	}
	inner := write(t, root, "p/real.jsonl", refusal(at, "t2", bashRefusal))
	proj := filepath.Join(root, "projects", "p")
	for name, to := range map[string]string{"out.jsonl": target, "in.jsonl": inner} {
		if err := os.Symlink(to, filepath.Join(proj, name)); err != nil {
			t.Skip("no symlinks here:", err)
		}
	}
	if err := os.Symlink(filepath.Join(outside, "gone.jsonl"), filepath.Join(proj, "broken.jsonl")); err != nil {
		t.Fatal(err)
	}
	s := scanned(t, root)
	sessions := map[string]bool{}
	for _, e := range s.Events() {
		sessions[e.Session] = true
	}
	if sessions["out"] || !sessions["real"] || !sessions["in"] || len(sessions) != 2 {
		t.Fatalf("read %v", sessions)
	}
}

func TestInsideRefusesWhatItCannotResolve(t *testing.T) {
	s := NewScanner(filepath.Join(t.TempDir(), "absent"), "")
	if s.inside(t.TempDir()) {
		t.Fatal("a root that does not exist contains nothing")
	}
}

func TestATranscriptThatCannotBeOpenedIsCountedNotHidden(t *testing.T) {
	root := t.TempDir()
	p := write(t, root, "p/a.jsonl", refusal(now.Add(-time.Hour), "t1", bashRefusal))
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	if f, err := os.Open(p); err == nil {
		f.Close()
		t.Skip("file mode is not enforced")
	}
	s := scanned(t, root)
	if s.Unreadable() != 1 || len(s.Events()) != 0 {
		t.Fatalf("unreadable %d events %d", s.Unreadable(), len(s.Events()))
	}
	os.Chmod(p, 0o600)
	s.Refresh(now)
	if s.Unreadable() != 0 || len(s.Events()) != 1 {
		t.Fatalf("after: unreadable %d events %d", s.Unreadable(), len(s.Events()))
	}
}

func TestEventsSurviveARestartAndABadOneIsNotTrusted(t *testing.T) {
	root, cache := t.TempDir(), filepath.Join(t.TempDir(), "usage.json")
	at := now.Add(-time.Hour)
	write(t, root, "p/a.jsonl", refusal(at, "t1", bashRefusal))
	s := NewScanner(filepath.Join(root, "projects"), cache)
	s.Refresh(now)
	s2 := NewScanner(filepath.Join(root, "projects"), cache)
	if got := s2.Events(); len(got) != 1 || got[0] != s.Events()[0] {
		t.Fatalf("round trip: %+v", got)
	}
	bad := `{"v":4,"ev":[{"t":1,"s":"","g":"guard-bash"},{"t":2,"s":"x","g":""},{"t":3,"s":"x","g":"guard-bash","x":"ok"}]}`
	if err := os.WriteFile(cache, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := NewScanner(filepath.Join(root, "projects"), cache).Events(); len(got) != 1 || got[0].Text != "ok" {
		t.Fatalf("%+v", got)
	}
}

func TestACacheOfTheOlderVersionIsRebuiltNotTrusted(t *testing.T) {
	root, cache := t.TempDir(), filepath.Join(t.TempDir(), "usage.json")
	write(t, root, "p/a.jsonl", refusal(now.Add(-time.Hour), "t1", bashRefusal))
	// A version 3 cache holds the files as read and no sessions: trusting it would
	// skip them, and their refusals would never be attributed.
	old := `{"v":3,"files":{"x":{"offset":1}},"refs":[{"h":3600,"g":"guard-bash","n":9}]}`
	if err := os.WriteFile(cache, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewScanner(filepath.Join(root, "projects"), cache)
	if len(s.Refusals()) != 0 {
		t.Fatalf("an old cache was loaded: %v", s.Refusals())
	}
	s.Refresh(now)
	if len(s.Events()) != 1 {
		t.Fatalf("not rebuilt: %+v", s.Events())
	}
}

func TestSessionOfTakesTheSessionOfASubagentTranscript(t *testing.T) {
	for p, want := range map[string]string{
		"/r/projects/p/abc.jsonl":                   "abc",
		"/r/projects/p/abc/subagents/agent-1.jsonl": "abc",
		"abc.jsonl": "abc",
	} {
		if got := sessionOf(p); got != want {
			t.Errorf("%s -> %s, want %s", p, got, want)
		}
	}
}

func TestTheEngineBuildsTheRefusalsViewFromTheEventsAndTheDenialLog(t *testing.T) {
	root := t.TempDir()
	at := now.Add(-10 * time.Minute)
	write(t, root, "p/s1.jsonl", refusal(at, "t1", stampRefusal), refusal(at, "t2", stampRefusal), refusal(at, "t3", stampRefusal))
	e := NewEngine(root, t.TempDir(), t.TempDir(), func(context.Context) ([]byte, error) { return nil, errors.New("no aiquota") })
	if e.Refusals() != nil {
		t.Fatal("a view before the first pass")
	}
	log := filepath.Join(t.TempDir(), "denials.jsonl")
	if err := os.WriteFile(log, []byte(fmt.Sprintf(`{"time":%q}`+"\n", at.UTC().Format(time.RFC3339Nano))), 0o600); err != nil {
		t.Fatal(err)
	}
	e.SetDenyLog(log)
	e.Step(context.Background(), now)
	r := e.Refusals()
	if r == nil || r.Cell.State != model.Partial || len(r.Rows) != 1 || r.Rows[0].Why != model.RefusalBurst || r.Check.Transcript != 3 || r.Check.Log != 1 || !r.Check.Disagree() {
		t.Fatalf("%+v", r)
	}
	snap := Source{Inner: fixedSnap{}, Eng: e}.Snapshot()
	if snap.Refusals != r {
		t.Fatal("the snapshot does not carry the refusals view")
	}
}

func TestTheEngineNamesReplystampsDenialLogByDefault(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	e := NewEngine(t.TempDir(), t.TempDir(), t.TempDir(), func(context.Context) ([]byte, error) { return nil, errors.New("no aiquota") })
	in := e.refusalInput(now)
	if in.LogErr != "" || !strings.HasSuffix(in.LogPath, filepath.Join("replystamp", "denials.jsonl")) {
		t.Fatalf("%+v", in)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	if in := e.refusalInput(now); in.LogErr == "" && in.LogPath == "" {
		t.Fatalf("no path and no reason: %+v", in)
	}
}
