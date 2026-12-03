package burn

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

func ts(sec int) string { return t0.Add(time.Duration(sec) * time.Second).Format(time.RFC3339Nano) }

// asst is an assistant entry; block is the content block it carries.
func asst(id string, sec int, in, cw5, cw1, cr, out int64, block string) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":%q,"model":"claude-test","content":[%s],"usage":{"input_tokens":%d,"cache_creation_input_tokens":%d,"cache_read_input_tokens":%d,"output_tokens":%d,"cache_creation":{"ephemeral_5m_input_tokens":%d,"ephemeral_1h_input_tokens":%d}}}}`,
		ts(sec), id, block, in, cw5+cw1, cr, out, cw5, cw1)
}

const (
	textBlock = `{"type":"text","text":"hi"}`
	toolBlock = `{"type":"tool_use","id":"toolu_1","name":"Bash","input":{}}`
)

func result(sec int, isErr bool, text string) string {
	b, _ := json.Marshal(text)
	return fmt.Sprintf(`{"type":"user","timestamp":%q,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","is_error":%v,"content":%s}]}}`, ts(sec), isErr, b)
}

func human(sec int, text string) string {
	b, _ := json.Marshal(text)
	return fmt.Sprintf(`{"type":"user","timestamp":%q,"message":{"role":"user","content":%s}}`, ts(sec), b)
}

func notification(sec int) string {
	return human(sec, "<task-notification>\n<task-id>a1</task-id>\n<status>completed</status>\n</task-notification>")
}

func inject(sec int, hook string, n int) string {
	b, _ := json.Marshal([]string{strings.Repeat("x", n)})
	return fmt.Sprintf(`{"type":"attachment","timestamp":%q,"attachment":{"type":"hook_additional_context","hookName":%q,"content":%s}}`, ts(sec), hook, b)
}

func stopBlock(sec int, command string) string {
	return fmt.Sprintf(`{"type":"attachment","timestamp":%q,"attachment":{"type":"hook_blocking_error","blockingError":{"blockingError":"no","command":%q}}}`, ts(sec), command)
}

func write(t *testing.T, path string, lines ...string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func summarize(t *testing.T, lines ...string) *FileSummary {
	t.Helper()
	s, err := Summarize(write(t, filepath.Join(t.TempDir(), "proj", "sess.jsonl"), lines...))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestStreamedMessageIsCountedOnce(t *testing.T) {
	s := summarize(t,
		asst("m1", 0, 2, 0, 100, 5000, 10, `{"type":"thinking","thinking":""}`),
		asst("m1", 1, 2, 0, 100, 5000, 10, textBlock),
		asst("m1", 2, 2, 0, 100, 5000, 480, toolBlock),
		asst("m2", 3, 1, 50, 0, 6000, 20, textBlock),
	)
	if len(s.Turns) != 2 {
		t.Fatalf("turns = %d, want 2 (three lines of m1 are one message)", len(s.Turns))
	}
	a := s.Turns[0]
	if a.In != 2 || a.CW1 != 100 || a.CW5 != 0 || a.CR != 5000 || a.Out != 480 || !a.Tool {
		t.Fatalf("m1 = %+v: want the fullest usage and the tool call of the last line", a)
	}
	if b := s.Turns[1]; b.CW5 != 50 || b.Tool {
		t.Fatalf("m2 = %+v", b)
	}
	if s.Session != "sess" || s.Project != "proj" || s.AgentID != "" {
		t.Fatalf("locate = %+v", s)
	}
}

func TestUnsplitCacheWriteIsFiveMinutes(t *testing.T) {
	line := `{"type":"assistant","timestamp":"` + ts(0) + `","message":{"id":"m","model":"x","usage":{"input_tokens":1,"cache_creation_input_tokens":70,"output_tokens":2}}}`
	s := summarize(t, line)
	if s.Turns[0].CW5 != 70 || s.Turns[0].CW1 != 0 {
		t.Fatalf("%+v", s.Turns[0])
	}
}

func TestSkippedEntries(t *testing.T) {
	bad := strings.Replace(asst("e", 0, 1, 0, 0, 0, 0, textBlock), `{"type":"assistant",`, `{"type":"assistant","isApiErrorMessage":true,`, 1)
	noID := strings.Replace(asst("", 1, 1, 0, 0, 0, 0, textBlock), `"id":""`, `"id":""`, 1)
	badTime := strings.Replace(asst("b", 2, 1, 0, 0, 0, 0, textBlock), ts(2), "yesterday", 1)
	s := summarize(t, bad, noID, badTime, `{"type":"assistant", broken`, `{"type":"queue-operation"}`)
	if len(s.Turns) != 0 {
		t.Fatalf("turns = %+v, want none", s.Turns)
	}
}

func TestRetryAfterRefusal(t *testing.T) {
	refused := "PreToolUse:Bash hook error: Refused: it does the work in the shell: a pipeline.\n\nit matched `a | b`"
	s := summarize(t,
		asst("a", 0, 1, 0, 0, 100, 1, toolBlock),
		result(1, true, refused),
		asst("b", 2, 1, 0, 0, 100, 1, toolBlock), // the retry
		result(3, false, "ok"),
		asst("c", 4, 1, 0, 0, 100, 1, toolBlock),
		result(5, true, "Permission to use Bash with command rm has been denied."),
		asst("d", 6, 1, 0, 0, 100, 1, toolBlock), // a permission retry
		result(7, true, "Permission for this action was denied by the classifier"),
		asst("e", 8, 1, 0, 0, 100, 1, textBlock),
		result(9, true, "just an error that mentions a hook error: nothing"),
		asst("f", 10, 1, 0, 0, 100, 1, textBlock),
		stopBlock(11, "~/.local/bin/replystamp --hook"),
		asst("g", 12, 1, 0, 0, 100, 1, textBlock), // after a Stop hook's block
		human(13, "go on"),
		asst("h", 14, 1, 0, 0, 100, 1, textBlock),
	)
	want := map[string]string{"a": "", "b": "guard-bash", "c": "", "d": PermissionDeny, "e": PermissionDeny, "f": "", "g": "replystamp", "h": ""}
	for i, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		if got := s.Turns[i].Cause; got != want[id] {
			t.Errorf("turn %s cause = %q, want %q", id, got, want[id])
		}
	}
}

func TestRefusalWordsInAHumanTurnAreNoRetry(t *testing.T) {
	s := summarize(t,
		result(0, true, "PreToolUse:Bash hook error: Refused: x"),
		human(1, "ok, retry"),
		asst("a", 2, 1, 0, 0, 0, 1, textBlock),
	)
	if s.Turns[0].Cause != "" {
		t.Fatalf("cause = %q: a message from the user between is not a retry", s.Turns[0].Cause)
	}
}

func TestUndecodableRefusalLines(t *testing.T) {
	s := summarize(t,
		`{"type":"user","message":{"content":[{"type":"tool_result","content":"hook error"`,
		`{"type":"user","message":{"content":"a string and a hook error but no tool_result items","x":"tool_result"}}`,
		`{"type":"user","message":{"content":[{"type":"text","text":"tool_result hook error"}]}}`,
		asst("a", 0, 1, 0, 0, 0, 1, textBlock),
	)
	if s.Turns[0].Cause != "" {
		t.Fatalf("cause = %q", s.Turns[0].Cause)
	}
}

func TestResultTextAsList(t *testing.T) {
	list := `{"type":"user","timestamp":"` + ts(0) + `","message":{"content":[{"type":"tool_result","is_error":true,"content":[{"type":"text","text":"PreToolUse:Bash hook error: This turn has written no text yet"}]}]}}`
	s := summarize(t, list, asst("a", 1, 1, 0, 0, 0, 1, textBlock))
	if s.Turns[0].Cause != "replystamp" {
		t.Fatalf("cause = %q", s.Turns[0].Cause)
	}
	if resultText(json.RawMessage(`42`)) != "" {
		t.Fatal("a number is no text")
	}
}

func TestIdleWake(t *testing.T) {
	s := summarize(t,
		human(0, "start"),
		asst("a", 1, 1, 0, 0, 100, 1, toolBlock),
		result(2, false, "started"),
		asst("b", 3, 1, 0, 0, 100, 1, textBlock),
		notification(10), // woken: answers with text only
		asst("c", 11, 1, 0, 0, 100, 1, `{"type":"thinking","thinking":""}`),
		asst("c", 12, 1, 0, 0, 100, 1, textBlock),
		notification(20), // woken: works
		asst("d", 21, 1, 0, 0, 100, 1, textBlock),
		asst("d", 22, 1, 0, 0, 100, 1, toolBlock), // the tool call is on a later line
		result(23, false, "ok"),
		asst("e", 24, 1, 0, 0, 100, 1, textBlock),
		notification(30),
		notification(31), // two in a row: the first woke nothing
		asst("f", 32, 1, 0, 0, 100, 1, textBlock),
	)
	idle := map[string]bool{}
	for i, id := range []string{"a", "b", "c", "d", "e", "f"} {
		idle[id] = s.Turns[i].Idle
	}
	for id, want := range map[string]bool{"a": false, "b": false, "c": true, "d": false, "e": false, "f": true} {
		if idle[id] != want {
			t.Errorf("turn %s idle = %v, want %v", id, idle[id], want)
		}
	}
	if len(s.Wakes) != 4 {
		t.Fatalf("wakes = %v, want 4", s.Wakes)
	}
}

func TestRawNotificationText(t *testing.T) {
	raw := `{"type":"user","timestamp":"` + ts(0) + `","message":{"content":"<task-notification>x</task-notification>"}}`
	s := summarize(t, raw, asst("a", 1, 1, 0, 0, 0, 1, textBlock))
	if len(s.Wakes) != 1 || !s.Turns[0].Idle {
		t.Fatalf("%+v", s)
	}
}

func TestIdleWakeWithoutTimestamp(t *testing.T) {
	s := summarize(t, `{"type":"user","message":{"content":"<task-notification>x</task-notification>"}}`, asst("a", 0, 1, 0, 0, 0, 1, textBlock))
	if len(s.Wakes) != 0 || !s.Turns[0].Idle {
		t.Fatalf("%+v", s)
	}
}

func TestInjectionCarriedUntilCompaction(t *testing.T) {
	s := summarize(t,
		asst("a", 0, 1, 0, 0, 200_000, 1, textBlock),
		inject(1, "PostToolUse:Bash", 400), // 100 tokens
		asst("b", 2, 1, 0, 0, 200_000, 1, textBlock),
		inject(3, "PostToolUse:Bash", 800), // 200 tokens
		asst("c", 4, 1, 0, 0, 200_000, 1, textBlock),
		asst("d", 5, 1, 0, 0, 20_000, 1, textBlock), // compacted
		inject(6, "SessionStart", 40),
		asst("e", 7, 1, 0, 0, 20_000, 1, textBlock),
		inject(8, "SessionStart", 0), // nothing injected
		`{"type":"attachment","timestamp":"x","attachment":{"type":"hook_additional_context","content":["y"]}}`, // no date
		`{"type":"attachment","attachment":{"type":"hook_additional_context","content":"not a list"}}`,
		`{"type":"attachment","attachment":{"type":"hook_success","content":"hook_additional_context"}}`,
		`{"type":"attachment","attachment":{"type":"hook_blocking_error"`, // cut
	)
	var carried []int64
	for _, u := range s.Turns {
		carried = append(carried, u.Carried)
	}
	want := []int64{0, 100, 300, 0, 10}
	for i := range want {
		if carried[i] != want[i] {
			t.Fatalf("carried = %v, want %v", carried, want)
		}
	}
	if len(s.Injects) != 3 || s.Injects[1].Bytes != 800 || s.Injects[1].Hook != "PostToolUse:Bash" {
		t.Fatalf("injects = %+v", s.Injects)
	}
}

func TestOversizeLineIsSkipped(t *testing.T) {
	huge := `{"type":"assistant","pad":"` + strings.Repeat("a", maxLine) + `"}`
	var got []string
	skipped, err := readLines(strings.NewReader("one\n"+huge+"\ntwo\nthree"), func(b []byte) { got = append(got, string(b)) })
	if err != nil || skipped != 1 || strings.Join(got, ",") != "one,two,three" {
		t.Fatalf("skipped=%d err=%v got=%v", skipped, err, got)
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, os.ErrClosed }

func TestReadLinesError(t *testing.T) {
	done := make(chan error, 1)
	go func() {
		_, err := readLines(errReader{}, func([]byte) {})
		done <- err
	}()
	select {
	case err := <-done:
		if err != os.ErrClosed {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("readLines does not stop at a read error")
	}
}

func TestSummarizeMissingFile(t *testing.T) {
	s, err := Summarize(filepath.Join(t.TempDir(), "none.jsonl"))
	if err == nil || s != nil {
		t.Fatalf("a missing file is an error, not a summary: %v, %v", s, err)
	}
}

func TestLocateSubAgent(t *testing.T) {
	root := t.TempDir()
	p := write(t, filepath.Join(root, "-Users-x-localhost", "sess-1", "subagents", "agent-abc.jsonl"), asst("a", 0, 5, 0, 900, 0, 1, textBlock))
	write(t, strings.TrimSuffix(p, ".jsonl")+".meta.json", `{"agentType":"implementer","description":"Fix it"}`)
	s, err := Summarize(p)
	if err != nil {
		t.Fatal(err)
	}
	if s.Session != "sess-1" || s.AgentID != "abc" || s.Kind != "implementer" || s.Desc != "Fix it" || s.Project != "-Users-x-localhost" {
		t.Fatalf("%+v", s)
	}
	// A meta file that is not JSON, or missing, leaves the type unknown.
	write(t, strings.TrimSuffix(p, ".jsonl")+".meta.json", `{broken`)
	if s, _ = Summarize(p); s.Kind != "" {
		t.Fatalf("kind = %q", s.Kind)
	}
	if s := locate(filepath.Join(root, "p", "s", "subagents", "agent-z.jsonl")); s.Kind != "" || s.AgentID != "z" {
		t.Fatalf("%+v", s)
	}
}

func TestLoadCache(t *testing.T) {
	root := t.TempDir()
	cache := filepath.Join(t.TempDir(), "sub", "burn.json")
	a := write(t, filepath.Join(root, "p", "a.jsonl"), asst("a", 0, 1, 0, 0, 0, 1, textBlock))
	write(t, filepath.Join(root, "p", "b.jsonl"), asst("b", 0, 1, 0, 0, 0, 1, textBlock))
	write(t, filepath.Join(root, "p", "notes.txt"), "not a transcript")
	old := write(t, filepath.Join(root, "p", "old.jsonl"), asst("o", 0, 1, 0, 0, 0, 1, textBlock))
	longAgo := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(old, longAgo, longAgo); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(a, filepath.Join(root, "p", "link.jsonl")); err != nil {
		t.Fatal(err)
	}
	cut := time.Now().Add(-time.Hour)

	sums, st := Load(root, cache, cut)
	if len(sums) != 2 || st.Files != 2 || st.Read != 2 || st.Cached != 0 || st.Bytes == 0 {
		t.Fatalf("cold: %d sums, %+v", len(sums), st)
	}
	sums, st = Load(root, cache, cut)
	if len(sums) != 2 || st.Cached != 2 || st.Read != 0 {
		t.Fatalf("warm: %d sums, %+v", len(sums), st)
	}
	// A file that grew is read again, the other is not.
	f, _ := os.OpenFile(a, os.O_APPEND|os.O_WRONLY, 0)
	fmt.Fprintln(f, asst("a2", 5, 1, 0, 0, 0, 1, textBlock))
	f.Close()
	sums, st = Load(root, cache, cut)
	if st.Read != 1 || st.Cached != 1 || turns(sums) != 3 {
		t.Fatalf("grown: %+v, %d turns", st, turns(sums))
	}
	// A file that went away leaves the cache.
	if err := os.Remove(filepath.Join(root, "p", "b.jsonl")); err != nil {
		t.Fatal(err)
	}
	if sums, _ = Load(root, cache, cut); len(sums) != 1 {
		t.Fatalf("%d sums after removal", len(sums))
	}
	var d cacheDoc
	raw, _ := os.ReadFile(cache)
	if json.Unmarshal(raw, &d) != nil || len(d.Files) != 1 {
		t.Fatalf("cache holds %d files, want 1", len(d.Files))
	}
	// A cache that is not readable, or of another version, is rebuilt.
	for _, junk := range []string{"{not json", `{"v":1,"files":{}}`, `{"v":2}`} {
		if err := os.WriteFile(cache, []byte(junk), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, st = Load(root, cache, cut); st.Read != 1 {
			t.Fatalf("junk cache %q: %+v", junk, st)
		}
	}
	// No cache file: nothing is kept.
	if _, st = Load(root, "", cut); st.Read != 1 {
		t.Fatalf("%+v", st)
	}
}

func turns(sums []*FileSummary) (n int) {
	for _, s := range sums {
		n += len(s.Turns)
	}
	return n
}

func TestLoadUnreadableAndUnwritable(t *testing.T) {
	root := t.TempDir()
	p := write(t, filepath.Join(root, "p", "a.jsonl"), asst("a", 0, 1, 0, 0, 0, 1, textBlock))
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(p, 0o644)
	if f, err := os.Open(p); err == nil {
		f.Close()
		t.Skip("running with rights to read a mode 0 file")
	}
	sums, st := Load(root, "", time.Now().Add(-time.Hour))
	if len(sums) != 0 || st.Unreadable != 1 || st.Files != 1 {
		t.Fatalf("%d sums, %+v: an unreadable transcript is counted, not taken as empty", len(sums), st)
	}
	// A cache path that cannot be created costs only the cache.
	os.Chmod(p, 0o644)
	blocker := write(t, filepath.Join(t.TempDir(), "file"), "x")
	if sums, _ = Load(root, filepath.Join(blocker, "burn.json"), time.Now().Add(-time.Hour)); len(sums) != 1 {
		t.Fatal("an unwritable cache must not lose the read")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "burn.json.tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	save(filepath.Join(dir, "burn.json"), cacheDoc{Version: cacheVersion})
	if _, err := os.Stat(filepath.Join(dir, "burn.json")); err == nil {
		t.Fatal("a cache must not be written over a name it cannot rename")
	}
	save(filepath.Join(dir, "x.json"), cacheDoc{Version: cacheVersion, Files: map[string]*cachedFile{"a": {Sum: &FileSummary{Turns: []Turn{{Carried: 1}}}}}})
	// A walk root that does not exist reads nothing.
	if sums, st = Load(filepath.Join(dir, "absent"), "", time.Time{}); len(sums) != 0 || st.Files != 0 {
		t.Fatalf("%+v", st)
	}
}

func fixture() []*FileSummary {
	sess := &FileSummary{Session: "11111111-aaaa", Project: "-Users-x-Documents-localhost", Turns: []Turn{
		{T: t0.Unix(), Model: "m-big", In: 10, CW1: 1000, CR: 160_000, Out: 100, Tool: true},
		{T: t0.Unix() + 1, Model: "m-big", In: 10, CR: 300_000, Out: 50, Cause: "guard-bash", Idle: true, Carried: 500},
		{T: t0.Unix() - 99999, Model: "m-old", In: 99, Out: 99}, // outside the window
	}, Injects: []Inject{{T: t0.Unix(), Hook: "PostToolUse:Bash", Bytes: 400}, {T: t0.Unix() - 99999, Hook: "x", Bytes: 4}}, Wakes: []int64{t0.Unix(), t0.Unix() - 99999}}
	agent := &FileSummary{Session: "11111111-aaaa", Project: "-Users-x-Documents-localhost", AgentID: "ag1", Kind: "implementer", Desc: "A rather long description of the task at hand", Turns: []Turn{
		{T: t0.Unix() + 2, Model: "m-small", In: 3, CW5: 20_000, CW1: 5000, CR: 100, Out: 7, Cause: "mutsweep"},
		{T: t0.Unix() + 3, Model: "m-small", In: 3, CR: 30_000, Out: 7},
	}}
	noType := &FileSummary{Session: "22222222-bbbb", AgentID: "ag2", Turns: []Turn{{T: t0.Unix() + 4, Model: "m-small", In: 1, CW5: 10, Out: 1}}}
	empty := &FileSummary{Session: "33333333", Turns: []Turn{{T: t0.Unix() - 99999}}}
	return []*FileSummary{sess, agent, noType, empty}
}

func TestBuild(t *testing.T) {
	r := Build(fixture(), t0.Add(-time.Hour), t0.Add(time.Hour), Stats{Files: 4})
	if r.Total.Turns != 5 || r.Agents != 2 || r.Wakes != 1 {
		t.Fatalf("total %+v agents %d wakes %d", r.Total, r.Agents, r.Wakes)
	}
	if len(r.Consumers) != 3 || r.Consumers[0].Kind != "session" || r.Consumers[0].Over150 != 2 || r.Consumers[0].Over250 != 1 {
		t.Fatalf("consumers = %+v", r.Consumers)
	}
	byName := map[string]Class{}
	for _, c := range r.Classes {
		byName[c.Name] = c
	}
	if c := byName[ClassRetry]; c.Turns != 2 || c.Top != "mutsweep" || len(c.Parts) != 2 {
		t.Fatalf("retry %+v", c)
	}
	if c := byName[ClassIdle]; c.Turns != 1 || c.Top != "11111111 (localhost)" {
		t.Fatalf("idle %+v", c)
	}
	if c := byName[ClassFixed]; c.Turns != 2 || c.Tokens != 25_003+11 || c.Top != "implementer" || c.Parts[1].Name != "(unknown type)" {
		t.Fatalf("fixed %+v", c)
	}
	// 400 bytes injected = 100 tokens at the 1h write rate, 500 carried at the read rate.
	if c := byName[ClassInject]; c.Turns != 1 || c.Tokens != 600 || c.Weighted != 100*WCW1+500*WCR || c.Top != "PostToolUse:Bash" {
		t.Fatalf("inject %+v", c)
	}
	if c := byName[ClassBig]; c.Turns != 2 || c.Top != "11111111 (localhost)" {
		t.Fatalf("big %+v", c)
	}
	if c := byName[ClassHuge]; c.Turns != 1 {
		t.Fatalf("huge %+v", c)
	}
	var shares float64
	for _, c := range r.Consumers {
		shares += c.Weighted()
	}
	if shares != r.Total.Weighted() {
		t.Fatalf("consumers add up to %v, total %v", shares, r.Total.Weighted())
	}
	if len(r.ByModel) != 2 {
		t.Fatalf("models %v", r.ByModel)
	}
}

func TestBuildEmpty(t *testing.T) {
	r := Build(nil, t0, t0, Stats{})
	for _, c := range r.Classes {
		if c.Pct != 0 || c.Top != "-" {
			t.Fatalf("%+v", c)
		}
	}
	var b bytes.Buffer
	Render(&b, r, 15)
	if !strings.Contains(b.String(), "0 turns") {
		t.Fatal(b.String())
	}
}

func TestTiesAreOrderedByName(t *testing.T) {
	mk := func(id, model, gate string) *FileSummary {
		return &FileSummary{Session: id, Turns: []Turn{{T: t0.Unix(), Model: model, In: 5, Cause: gate}}}
	}
	r := Build([]*FileSummary{mk("a", "m2", "zz"), mk("b", "m1", "aa")}, t0.Add(-time.Hour), t0.Add(time.Hour), Stats{})
	if r.Classes[0].Parts[0].Name != "aa" {
		t.Fatalf("parts of equal weight are ordered by name: %+v", r.Classes[0].Parts)
	}
	var b bytes.Buffer
	Render(&b, r, 5)
	if strings.Index(b.String(), "m1 ") > strings.Index(b.String(), "m2 ") {
		t.Fatalf("models of equal weight are ordered by name:\n%s", b.String())
	}
}

func TestRefusalAmongOtherItems(t *testing.T) {
	line := `{"type":"user","timestamp":"` + ts(0) + `","message":{"content":[{"type":"text","text":"x"},{"type":"tool_result","is_error":true,"content":"PreToolUse:Bash hook error: Refused: y"}]}}`
	s := summarize(t, line, `{"type":"attachment","timestamp":"`+ts(1)+`","attachment":{"type":"date"}}`, asst("a", 2, 1, 0, 0, 0, 1, textBlock))
	if s.Turns[0].Cause != "guard-bash" {
		t.Fatalf("cause = %q", s.Turns[0].Cause)
	}
}

func TestConsumerOrderTies(t *testing.T) {
	mk := func(id string) *FileSummary {
		return &FileSummary{Session: id, Turns: []Turn{{T: t0.Unix(), In: 5}}}
	}
	r := Build([]*FileSummary{mk("b"), mk("a")}, t0.Add(-time.Hour), t0.Add(time.Hour), Stats{})
	if r.Consumers[0].Session != "a" {
		t.Fatalf("equal consumers are ordered by id: %+v", r.Consumers)
	}
}

func TestHeavierComesFirstWhateverTheName(t *testing.T) {
	mk := func(id, model string, in int64) *FileSummary {
		return &FileSummary{Session: id, Turns: []Turn{{T: t0.Unix(), Model: model, In: in}}}
	}
	r := Build([]*FileSummary{mk("a", "m1", 1), mk("z", "m2", 9)}, t0.Add(-time.Hour), t0.Add(time.Hour), Stats{})
	if r.Consumers[0].Session != "z" {
		t.Fatalf("the heavier consumer comes first: %+v", r.Consumers)
	}
	var b bytes.Buffer
	Render(&b, r, 5)
	if strings.Index(b.String(), "m2 ") > strings.Index(b.String(), "m1 ") {
		t.Fatalf("the heavier model comes first:\n%s", b.String())
	}
}

// A user line without a refusal word must be dropped by the byte filter before
// any JSON decoding: that filter is what keeps a week of transcripts readable
// in seconds, so its cost is asserted.
func TestPlainUserLineIsNotDecoded(t *testing.T) {
	p := &parser{sum: &FileSummary{}, idx: map[string]int{}}
	line := []byte(result(0, false, "all good, nothing to see"))
	if n := testing.AllocsPerRun(20, func() { p.user(line) }); n != 0 {
		t.Fatalf("a plain tool result allocated %v times", n)
	}
}

func TestAttachmentsAreFilteredBeforeDecoding(t *testing.T) {
	p := &parser{sum: &FileSummary{}, idx: map[string]int{}}
	plain := []byte(`{"type":"attachment","timestamp":"` + ts(0) + `","attachment":{"type":"date"}}`)
	if n := testing.AllocsPerRun(20, func() { p.attachment(plain) }); n != 0 {
		t.Fatalf("an unrelated attachment allocated %v times", n)
	}
	// The mark in another attachment's text is not an injection.
	decoy := []byte(`{"type":"attachment","timestamp":"` + ts(0) + `","attachment":{"type":"note","content":["hook_additional_context"]}}`)
	p.attachment(decoy)
	if len(p.sum.Injects) != 0 || p.cum != 0 || p.retry != "" {
		t.Fatalf("a decoy attachment was counted: %+v", p)
	}
}

func TestRender(t *testing.T) {
	r := Build(fixture(), t0.Add(-time.Hour), t0.Add(time.Hour), Stats{Files: 4, Cached: 1})
	var b bytes.Buffer
	Render(&b, r, 2)
	out := b.String()
	for _, want := range []string{"BY MODEL", "TOP 2 CONSUMERS", "WASTE CLASSES", "retries by gate", "guard-bash", "mutsweep", "session 11111111 (localhost)", "context: ", "5 turns", "2 sub-agents started"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "agent (unknown") {
		t.Errorf("the third consumer is beyond --top 2:\n%s", out)
	}
	b.Reset()
	Render(&b, r, 50)
	if !strings.Contains(b.String(), "agent implementer A rather long description of the …") {
		t.Errorf("an agent is named by its type and description:\n%s", b.String())
	}
}

func TestHelpers(t *testing.T) {
	for n, want := range map[int64]string{7: "7", 1500: "1.5k", 25_000: "25k", 3_400_000: "3.4M", 5_600_000_000: "5.60G"} {
		if got := Num(n); got != want {
			t.Errorf("Num(%d) = %q, want %q", n, got, want)
		}
	}
	if short("abc") != "abc" || short("0123456789") != "01234567" {
		t.Fatal("short")
	}
	if projectName("") != "(none)" || projectName("-Users-x-localhost") != "(localhost)" || projectName("-Users-x-localhost-cloud-boot") != "cloud-boot" ||
		projectName("-Users-david-delavennat") != "-Users-david-delavennat" || len([]rune(projectName(strings.Repeat("é", 40)))) != 24 {
		t.Fatal("projectName")
	}
	if pct(1, 0) != 0 || pctF(1, 0) != 0 || pct(1, 4) != 25 || pctF(1, 4) != 25 {
		t.Fatal("pct")
	}
	if trunc("abc", 5) != "abc" || trunc("abcdef", 4) != "abc…" {
		t.Fatal("trunc")
	}
}
