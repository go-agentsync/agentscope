package bgtask

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const ts = "2026-12-02T10:00:00.000Z"

var tsUnix = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC).Unix()

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	// Claude Code writes "<" raw; json.Marshal would write <.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatal(err)
	}
	return bytes.TrimSpace(buf.Bytes())
}

func useLine(t *testing.T, name, id string, bg bool, cmd, desc string) []byte {
	return mustJSON(t, map[string]any{"type": "assistant", "timestamp": ts, "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_use", "id": id, "name": name, "input": map[string]any{"command": cmd, "description": desc, "run_in_background": bg}},
	}}})
}

func resultLine(t *testing.T, useID string, res map[string]any) []byte {
	return mustJSON(t, map[string]any{"type": "user", "timestamp": ts, "toolUseResult": res, "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_result", "tool_use_id": useID, "content": "x"},
	}}})
}

func noteLine(t *testing.T, op, status, summary, id string) []byte {
	content := "<task-notification>\n<task-id>" + id + "</task-id>\n<status>" + status + "</status>\n<summary>" + summary + "</summary>\n</task-notification>"
	return mustJSON(t, map[string]any{"type": "queue-operation", "operation": op, "timestamp": ts, "content": content})
}

func TestABashLaunchTakesItsTitleAndWaitsFromItsToolUse(t *testing.T) {
	var pend []Pending
	if evs := Parse(useLine(t, "Bash", "tu1", true, "prwait -repo o/r 12", "wait for CI"), "s1", "proj", "", &pend); evs != nil || len(pend) != 1 {
		t.Fatalf("a tool_use is no event: %v %v", evs, pend)
	}
	evs := Parse(resultLine(t, "tu1", map[string]any{"backgroundTaskId": "b123"}), "s1", "proj", "", &pend)
	want := Event{T: tsUnix, Session: "s1", Proj: "proj", Op: OpLaunch, ID: "b123", Kind: "bash", Title: "wait for CI", Waits: "PR o/r#12"}
	if len(evs) != 1 || evs[0] != want {
		t.Fatalf("%+v want %+v", evs, want)
	}
	if len(pend) != 0 {
		t.Fatalf("the launch stays pending after its result: %v", pend)
	}
}

func TestACommandIsTheTitleWhenThereIsNoDescriptionAndIsRedacted(t *testing.T) {
	var pend []Pending
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	Parse(useLine(t, "Bash", "tu1", true, "curl -H 'Authorization: token "+secret+"' https://x", ""), "s", "p", "", &pend)
	if len(pend) != 1 || strings.Contains(pend[0].Title, secret) || pend[0].Title == "" {
		t.Fatalf("%+v", pend)
	}
}

func TestAnAgentLaunchTakesItsDescriptionFromTheResult(t *testing.T) {
	var pend []Pending
	Parse(useLine(t, "Agent", "tu2", true, "", "review it"), "s1", "p", "", &pend)
	evs := Parse(resultLine(t, "tu2", map[string]any{"status": "async_launched", "agentId": "a77", "description": "review it now"}), "s1", "p", "", &pend)
	if len(evs) != 1 || evs[0].Kind != "agent" || evs[0].ID != "a77" || evs[0].Title != "review it now" || evs[0].Op != OpLaunch {
		t.Fatalf("%+v", evs)
	}
	// With no description in the result, the one of the tool_use is used.
	Parse(useLine(t, "Agent", "tu3", true, "", "from the use"), "s1", "p", "", &pend)
	evs = Parse(resultLine(t, "tu3", map[string]any{"status": "async_launched", "agentId": "a78"}), "s1", "p", "", &pend)
	if len(evs) != 1 || evs[0].Title != "from the use" {
		t.Fatalf("%+v", evs)
	}
}

func TestOnlyBackgroundToolUsesAreKeptAndTheRingIsBounded(t *testing.T) {
	var pend []Pending
	Parse(useLine(t, "Bash", "x", false, "ls", "d"), "s", "p", "", &pend)
	Parse(mustJSON(t, map[string]any{"type": "user", "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": "u", "input": map[string]any{"run_in_background": true}}}}}), "s", "p", "", &pend)
	Parse(mustJSON(t, map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "input": map[string]any{"run_in_background": true}}}}}), "s", "p", "", &pend)
	Parse(mustJSON(t, map[string]any{"type": "assistant", "message": map[string]any{"content": "run_in_background"}}), "s", "p", "", &pend)
	if len(pend) != 0 {
		t.Fatalf("kept: %v", pend)
	}
	for i := range 40 {
		Parse(useLine(t, "Bash", "id"+string(rune('a'+i%26))+string(rune('a'+i/26)), true, "sleep 1", "d"), "s", "p", "", &pend)
	}
	if len(pend) != maxRing || pend[len(pend)-1].ToolUse != "idnb" {
		t.Fatalf("%d kept, last %q", len(pend), pend[len(pend)-1].ToolUse)
	}
}

func TestALaunchResultThatIsNotOneIsIgnored(t *testing.T) {
	var pend []Pending
	for name, line := range map[string][]byte{
		"not json":      []byte(`backgroundTaskId {`),
		"assistant":     mustJSON(t, map[string]any{"type": "assistant", "timestamp": ts, "toolUseResult": map[string]any{"backgroundTaskId": "b1"}}),
		"no timestamp":  mustJSON(t, map[string]any{"type": "user", "toolUseResult": map[string]any{"backgroundTaskId": "b1"}}),
		"no ids":        mustJSON(t, map[string]any{"type": "user", "timestamp": ts, "toolUseResult": map[string]any{"status": "async_launched"}}),
		"sync agent":    mustJSON(t, map[string]any{"type": "user", "timestamp": ts, "toolUseResult": map[string]any{"agentId": "a1", "status": "completed", "note": "async_launched"}}),
		"string result": mustJSON(t, map[string]any{"type": "user", "timestamp": ts, "toolUseResult": "backgroundTaskId"}),
	} {
		if evs := Parse(line, "s", "p", "", &pend); evs != nil {
			t.Errorf("%s: %+v", name, evs)
		}
	}
	// A launch whose tool_use was never seen has no title but is still a launch.
	evs := Parse(mustJSON(t, map[string]any{"type": "user", "timestamp": ts, "toolUseResult": map[string]any{"backgroundTaskId": "b1"}, "message": map[string]any{"content": "text"}}), "s", "p", "", &pend)
	if len(evs) != 1 || evs[0].Title != "" {
		t.Fatalf("%+v", evs)
	}
}

func TestANotificationIsReadOnceFromItsEnqueue(t *testing.T) {
	var pend []Pending
	line := noteLine(t, "enqueue", "completed", `Background command "wait" completed (exit code 0)`, "b1")
	evs := Parse(line, "s1", "p", "", &pend)
	want := Event{T: tsUnix, Session: "s1", Proj: "p", Op: OpNotify, ID: "b1", Kind: "bash", Class: ClassFinished}
	if len(evs) != 1 || evs[0] != want {
		t.Fatalf("%+v want %+v", evs, want)
	}
	if evs := Parse(noteLine(t, "dequeue", "completed", "x", "b1"), "s1", "p", "", &pend); evs != nil {
		t.Fatalf("a dequeue is the same notification: %+v", evs)
	}
	att := mustJSON(t, map[string]any{"type": "attachment", "timestamp": ts, "attachment": map[string]any{"type": "queued_command", "prompt": "<task-notification><task-id>b1</task-id><status>completed</status></task-notification>"}})
	if evs := Parse(att, "s1", "p", "", &pend); evs != nil {
		t.Fatalf("an attachment is the same notification: %+v", evs)
	}
	text := mustJSON(t, map[string]any{"type": "queue-operation", "operation": "enqueue", "timestamp": ts, "content": "I saw <task-notification> in a file"})
	if evs := Parse(text, "s1", "p", "", &pend); evs != nil {
		t.Fatalf("quoted text is no notification: %+v", evs)
	}
}

func TestEveryClassOfNotification(t *testing.T) {
	cases := []struct {
		status, summary string
		kind, class     string
		quota           bool
	}{
		{"completed", `Agent "x" is waiting on its own background work`, "agent", ClassWaiting, false},
		{"completed", `Agent "x" finished`, "agent", ClassFinished, false},
		{"completed", `Agent "x" came to rest`, "agent", ClassFinished, false},
		{"completed", `Agent "x" came to rest with an error: Agent stalled`, "agent", ClassFailed, false},
		{"failed", `Agent "x" failed: Agent stalled: no progress for 600s`, "agent", ClassFailed, false},
		{"failed", `Agent "x" failed: Agent terminated early due to an API error: You've hit your 5-hour limit · resets 6pm`, "agent", ClassFailed, true},
		{"failed", `Background command "x" failed with exit code 2`, "bash", ClassFailed, false},
		{"killed", `Agent "x" was stopped`, "agent", ClassStopped, false},
		{"stopped", `Agent "x" was stopped by user`, "agent", ClassStopped, false},
	}
	for _, c := range cases {
		evs := Parse(noteLine(t, "enqueue", c.status, c.summary, "id1"), "s", "p", "", new([]Pending))
		if len(evs) != 1 || evs[0].Class != c.class || evs[0].Kind != c.kind || evs[0].Quota != c.quota {
			t.Errorf("%s / %s: %+v", c.status, c.summary, evs)
			continue
		}
		if (c.class == ClassFailed) != (evs[0].Detail != "") {
			t.Errorf("%s: detail %q", c.summary, evs[0].Detail)
		}
	}
	// A failure keeps its own words, without the verb before them.
	evs := Parse(noteLine(t, "enqueue", "failed", `Agent "x" failed: boom`, "id1"), "s", "p", "", new([]Pending))
	if evs[0].Detail != "boom" {
		t.Fatalf("%q", evs[0].Detail)
	}
	// A hit limit that is no failure is not a quota failure.
	evs = Parse(noteLine(t, "enqueue", "completed", `Agent "x" finished: you hit your limit`, "id1"), "s", "p", "", new([]Pending))
	if evs[0].Quota {
		t.Fatal("quota on a finished task")
	}
	// A limit message needs both words.
	evs = Parse(noteLine(t, "enqueue", "failed", `Agent "x" failed: hit your pace`, "id1"), "s", "p", "", new([]Pending))
	if evs[0].Quota {
		t.Fatal("quota without limit")
	}
	evs = Parse(noteLine(t, "enqueue", "failed", `Agent "x" failed: the limit of your plan`, "id1"), "s", "p", "", new([]Pending))
	if evs[0].Quota {
		t.Fatal("quota without hit your")
	}
}

func TestANotificationThatCannotBeReadIsNotGuessed(t *testing.T) {
	for name, line := range map[string][]byte{
		"unknown status": noteLine(t, "enqueue", "weird", `Agent "x" finished`, "id1"),
		"no id":          noteLine(t, "enqueue", "completed", `Agent "x" finished`, ""),
		"not json":       []byte(`<task-notification> {`),
		"no timestamp":   mustJSON(t, map[string]any{"type": "queue-operation", "operation": "enqueue", "content": "<task-notification><task-id>a</task-id><status>completed</status></task-notification>"}),
		"content list":   mustJSON(t, map[string]any{"type": "queue-operation", "operation": "enqueue", "timestamp": ts, "content": []string{"<task-notification>"}}),
	} {
		if evs := Parse(line, "s", "p", "", new([]Pending)); evs != nil {
			t.Errorf("%s: %+v", name, evs)
		}
	}
	if Parse([]byte(`{"type":"user"}`), "s", "p", "", new([]Pending)) != nil {
		t.Error("an unrelated line is an event")
	}
}

func TestTagReadsTheFirstElementOrNothing(t *testing.T) {
	mustNotPanic(t, "tag", func() {
		if got := tag("<a> x </a><a>y</a>", "a"); got != "x" {
			t.Errorf("first element: %q", got)
		}
		if got := tag("<a>x", "a"); got != "" {
			t.Errorf("unclosed: %q", got)
		}
		if got := tag("b", "a"); got != "" {
			t.Errorf("absent: %q", got)
		}
	})
}

func TestWaitsOn(t *testing.T) {
	for cmd, want := range map[string]string{
		"prwait -repo go-x/y 82":                           "PR go-x/y#82",
		"cd /x && prwait --repo=go-x/y @main":              "PR go-x/y#main",
		"prwait -repo go-x/y !12345":                       "PR go-x/y#12345",
		"ratewait --rest 300":                              "REST budget >= 300",
		"agentsync claim --wait --note x go-agentsync/abc": "lease go-agentsync/abc",
		"agentsync claim --note x go-a/b":                  "",
		"ls -l":                                            "",
		"":                                                 "",
	} {
		if got := WaitsOn(cmd); got != want {
			t.Errorf("%q: %q want %q", cmd, got, want)
		}
	}
}

func TestClipOfNothingCostsNothing(t *testing.T) {
	if n := testing.AllocsPerRun(100, func() { Clip("", "/home/me", MaxText) }); n != 0 {
		t.Fatalf("%v allocations for an empty text", n)
	}
}

func TestClipRedactsCollapsesAndCaps(t *testing.T) {
	if got := Clip("", "/h", 10); got != "" {
		t.Fatal(got)
	}
	if got := Clip("cd /home/me/x   &&\n ls", "/home/me", 40); got != "cd ~/x && ls" {
		t.Fatalf("%q", got)
	}
	if got := Clip("/x", "/", 40); got != "/x" {
		t.Fatalf("%q", got)
	}
	if got := Clip("héllo wörld", "", 6); got != "héllo…" {
		t.Fatalf("%q", got)
	}
	if got := Clip("abc", "", 3); got != "abc" {
		t.Fatalf("%q", got)
	}
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	if got := Clip("token "+secret, "", 100); strings.Contains(got, secret) {
		t.Fatalf("not redacted: %q", got)
	}
}
