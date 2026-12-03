package usage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-agentsync/agentscope/bgtask"
	"github.com/go-agentsync/agentscope/model"
	"github.com/go-agentsync/agentscope/names"
)

func stamp(at time.Time) string { return at.UTC().Format(time.RFC3339Nano) }

// bgLaunch is the assistant entry that starts a background shell and the user
// entry that carries its task id, as Claude Code writes them.
func bgLaunch(at time.Time, use, id, desc string) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"content":[{"type":"tool_use","id":%q,"name":"Bash","input":{"command":"prwait -repo o/r 7","description":%q,"run_in_background":true}}]}}`+"\n", stamp(at), use, desc) +
		fmt.Sprintf(`{"type":"user","timestamp":%q,"toolUseResult":{"backgroundTaskId":%q},"message":{"content":[{"type":"tool_result","tool_use_id":%q,"content":"started"}]}}`+"\n", stamp(at), id, use)
}

func bgNotify(at time.Time, id, status, summary string) string {
	return fmt.Sprintf(`{"type":"queue-operation","operation":"enqueue","timestamp":%q,"content":"<task-notification>\n<task-id>%s</task-id>\n<status>%s</status>\n<summary>%s</summary>\n</task-notification>"}`+"\n", stamp(at), id, status, summary)
}

func TestScannerKeepsTheBackgroundLaunchesAndNotificationsOfEveryTranscript(t *testing.T) {
	root := t.TempDir()
	at := now.Add(-time.Hour)
	write(t, root, "proj/s1.jsonl", bgLaunch(at, "u1", "b1", "wait for CI"), bgNotify(at.Add(time.Minute), "b1", "completed", `Background command 'x' completed`))
	write(t, root, "proj/s1/subagents/agent-1.jsonl", bgLaunch(at, "u2", "b2", "in a sub-agent"))
	s := NewScanner(filepath.Join(root, "projects"), "")
	s.Refresh(now)
	evs := s.BgEvents()
	if len(evs) != 3 {
		t.Fatalf("%+v", evs)
	}
	bySess := map[string]int{}
	for _, e := range evs {
		bySess[e.Session+"/"+e.Proj]++
		if e.ID == "b1" && e.Op == bgtask.OpLaunch && (e.Title != "wait for CI" || e.Waits != "PR o/r#7") {
			t.Errorf("%+v", e)
		}
	}
	if bySess["s1/proj"] != 3 { // the sub-agent's task belongs to its parent session
		t.Fatalf("%v", bySess)
	}
	if evs[0].T > evs[1].T || evs[1].T > evs[2].T {
		t.Fatalf("not oldest first: %+v", evs)
	}
}

func TestScannerDropsBackgroundEventsPastTheWindow(t *testing.T) {
	root := t.TempDir()
	old := now.Add(-time.Duration(model.BgWindowSec+3600) * time.Second)
	p := write(t, root, "proj/s1.jsonl", bgLaunch(old, "u1", "old", "too old"), bgLaunch(now.Add(-time.Hour), "u2", "new", "recent"))
	if err := os.Chtimes(p, now, now); err != nil {
		t.Fatal(err)
	}
	s := NewScanner(filepath.Join(root, "projects"), "")
	s.Refresh(now)
	if evs := s.BgEvents(); len(evs) != 1 || evs[0].ID != "new" {
		t.Fatalf("%+v", evs)
	}
	// Later, what was kept falls out of the window.
	s.Refresh(now.Add(3 * 24 * time.Hour))
	if evs := s.BgEvents(); len(evs) != 0 {
		t.Fatalf("%+v", evs)
	}
}

func TestScannerBoundsTheBackgroundEvents(t *testing.T) {
	s := NewScanner(t.TempDir(), "")
	fs := &fileState{ses: "s", proj: "p"}
	line := []byte(bgNotify(now, "b1", "completed", "x"))
	for range maxBgEvents + 5 {
		s.foldBg(line, fs)
	}
	if len(s.bgs) != maxBgEvents {
		t.Fatalf("%d kept", len(s.bgs))
	}
}

func TestBackgroundEventsAndAPendingLaunchSurviveARestartWithoutBeingCountedTwice(t *testing.T) {
	root, cache := t.TempDir(), filepath.Join(t.TempDir(), "usage.json")
	at := now.Add(-time.Hour)
	launchOnly := bgLaunch(at, "u1", "b1", "wait for CI")
	toolUse := launchOnly[:indexOfNewline(launchOnly)+1] // the tool_use alone
	rest := launchOnly[len(toolUse):]
	p := write(t, root, "proj/s1.jsonl", toolUse, bgNotify(at, "n1", "completed", "x"))
	s := NewScanner(filepath.Join(root, "projects"), cache)
	s.Refresh(now)
	s.Refresh(now) // nothing new
	if len(s.BgEvents()) != 1 {
		t.Fatalf("%+v", s.BgEvents())
	}
	s2 := NewScanner(filepath.Join(root, "projects"), cache)
	if len(s2.BgEvents()) != 1 {
		t.Fatalf("cache not loaded: %+v", s2.BgEvents())
	}
	// The result of the launch arrives after the restart: its title comes from the
	// tool_use read before.
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(rest)
	f.Close()
	s2.Refresh(now)
	evs := s2.BgEvents()
	if len(evs) != 2 {
		t.Fatalf("%+v", evs)
	}
	var launch bgtask.Event
	for _, e := range evs {
		if e.Op == bgtask.OpLaunch {
			launch = e
		}
	}
	if launch.ID != "b1" || launch.Title != "wait for CI" {
		t.Fatalf("%+v", launch)
	}
}

func indexOfNewline(s string) int {
	for i := range len(s) {
		if s[i] == '\n' {
			return i
		}
	}
	return -1
}

func TestProjectOfIsTheFirstDirectoryBelowTheRoot(t *testing.T) {
	s := NewScanner("/r/projects", "")
	for in, want := range map[string]string{
		"/r/projects/proj/s1.jsonl":                   "proj",
		"/r/projects/proj/s1/subagents/agent-1.jsonl": "proj",
		"/r/projects/top.jsonl":                       "",
		"/r/projects":                                 "",
		"/elsewhere/proj/s1.jsonl":                    "",
		"/r/projectsx/proj/s1.jsonl":                  "",
		"/r/projects/../outside/s1.jsonl":             "",
	} {
		if got := s.projectOf(in); got != want {
			t.Errorf("%s: %q want %q", in, got, want)
		}
	}
}

func registry(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, "sessions", name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLiveSessionsAreTheOnesWithALiveSocketAndTheLatestEntryWins(t *testing.T) {
	old := names.SocketLive
	names.SocketLive = func(p string) bool { return p != "/dead" }
	t.Cleanup(func() { names.SocketLive = old })
	dir := t.TempDir()
	registry(t, dir, map[string]string{
		"1.json": `{"pid":1,"sessionId":"busy","messagingSocketPath":"/a","status":"busy","updatedAt":10}`,
		"2.json": `{"pid":2,"sessionId":"idle","messagingSocketPath":"/b","status":"idle","updatedAt":10}`,
		"3.json": `{"pid":3,"sessionId":"gone","messagingSocketPath":"/dead","status":"busy","updatedAt":10}`,
		"4.json": `{"pid":4,"sessionId":"nosock","status":"busy","updatedAt":10}`,
		"5.json": `{"pid":5,"sessionId":"twice","messagingSocketPath":"/c","status":"busy","updatedAt":5}`,
		"6.json": `{"pid":6,"sessionId":"twice","messagingSocketPath":"/c","status":"idle","updatedAt":9}`,
		"7.json": `{"pid":7,"sessionId":"twice","messagingSocketPath":"/c","status":"busy","updatedAt":2}`,
	})
	got := liveSessions(dir)
	if len(got) != 3 || got["busy"].Idle || !got["idle"].Idle || !got["twice"].Idle {
		t.Fatalf("%+v", got)
	}
	// A registry that cannot be read is nil, not "nobody is alive".
	if got := liveSessions(filepath.Join(dir, "absent")); got != nil {
		t.Fatalf("%+v", got)
	}
	empty := t.TempDir()
	registry(t, empty, nil)
	if got := liveSessions(empty); got == nil || len(got) != 0 {
		t.Fatalf("an empty registry is an empty map: %+v", got)
	}
}

func TestTheEngineBuildsTheBackgroundViewFromTheTranscriptsTheRegistryAndTheOutputFiles(t *testing.T) {
	old := names.SocketLive
	names.SocketLive = func(string) bool { return true }
	t.Cleanup(func() { names.SocketLive = old })
	root := t.TempDir()
	at := now.Add(-5 * time.Minute)
	write(t, root, "proj/live.jsonl", bgLaunch(at, "u1", "b1", "wait for CI"))
	write(t, root, "proj/dead.jsonl", bgLaunch(at, "u2", "b2", "left behind"))
	registry(t, root, map[string]string{"1.json": `{"pid":1,"sessionId":"live","messagingSocketPath":"/a","status":"busy","updatedAt":10}`})
	outputs := t.TempDir()
	out := filepath.Join(outputs, "proj", "live", "tasks")
	if err := os.MkdirAll(out, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "b1.output"), []byte("polling...\nCI is green\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(out, "b1.output"), now.Add(-time.Minute), now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	e := NewEngine(root, t.TempDir(), t.TempDir(), func(context.Context) ([]byte, error) { return nil, errors.New("no aiquota") })
	e.SetTasksDir(outputs)
	if e.Background() != nil {
		t.Fatal("a view before the first pass")
	}
	e.Step(context.Background(), now)
	b := e.Background()
	if b == nil || b.Cell.State != model.Measured || b.Running != 1 || b.Orphaned != 1 || b.Sessions != 2 || len(b.Rows) != 2 {
		t.Fatalf("%+v", b)
	}
	var seen int
	for _, r := range b.Rows {
		switch r.ID {
		case "b1":
			seen++
			if r.State != model.BgRunning || r.Output != "CI is green" || r.Title != "wait for CI" || r.Waits != "PR o/r#7" {
				t.Errorf("%+v", r)
			}
		case "b2":
			seen++
			if r.State != model.BgOrphaned {
				t.Errorf("%+v", r)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("%+v", b.Rows)
	}
	snap := Source{Inner: fixedSnap{}, Eng: e}.Snapshot()
	if snap.Background != b {
		t.Fatal("the snapshot does not carry the background view")
	}
}

func TestTheBackgroundViewSaysItDoesNotKnowWhenTheRegistryCannotBeRead(t *testing.T) {
	root := t.TempDir()
	write(t, root, "proj/s1.jsonl", bgLaunch(now.Add(-time.Minute), "u1", "b1", "x"))
	e := NewEngine(root, t.TempDir(), t.TempDir(), func(context.Context) ([]byte, error) { return nil, errors.New("no aiquota") })
	e.SetTasksDir("")
	e.Step(context.Background(), now)
	b := e.Background()
	if b == nil || !b.NoRegistry || b.Cell.State != model.Partial || b.Orphaned != 0 || b.Running != 1 {
		t.Fatalf("%+v", b)
	}
	// An engine with no claude directory has no registry either.
	e.claudeDir = ""
	if in := e.backgroundInput(now); in.Sessions != nil {
		t.Fatalf("%+v", in.Sessions)
	}
}
