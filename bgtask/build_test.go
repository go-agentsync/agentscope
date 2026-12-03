package bgtask

import (
	"strings"
	"testing"
	"time"

	"github.com/go-agentsync/agentscope/model"
)

var now = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func ago(d time.Duration) int64 { return now.Add(-d).Unix() }

func launch(session, id, kind string, at int64) Event {
	return Event{T: at, Session: session, Proj: "p", Op: OpLaunch, ID: id, Kind: kind, Title: "t-" + id}
}

func note(session, id, kind, class string, at int64) Event {
	return Event{T: at, Session: session, Proj: "p", Op: OpNotify, ID: id, Kind: kind, Class: class}
}

var alive = map[string]Session{"s1": {}}

func build(evs []Event, sessions map[string]Session, stat func(string, string, string) (Output, bool)) *model.Background {
	return Build(Input{Now: now, Events: evs, Scanned: true, Sessions: sessions, Stat: stat})
}

func TestBeforeTheFirstPassTheViewIsNotMeasuredNotEmpty(t *testing.T) {
	b := Build(Input{Now: now, Events: []Event{launch("s1", "b1", "bash", ago(time.Minute))}})
	if b.Cell.State != model.NotMeasured || b.Cell.Reason == "" || len(b.Rows) != 0 || b.At != now.Unix() {
		t.Fatalf("%+v", b)
	}
}

func TestARecentLaunchWithoutAFileRunsAndAnOldOneIsUnknown(t *testing.T) {
	b := build([]Event{launch("s1", "b1", "bash", ago(time.Minute)), launch("s1", "b2", "bash", ago(2*time.Hour))}, alive, nil)
	if b.Running != 1 || b.Unknown != 1 || b.Cell.State != model.Measured || b.Sessions != 1 {
		t.Fatalf("%+v", b)
	}
	// Unknown is listed (it is open) and is amber, never red on its own.
	if len(b.Rows) != 2 || b.Rows[0].State != model.BgUnknown || b.Rows[0].Level() != model.LevelAmber || b.Rows[1].Level() != model.LevelGreen {
		t.Fatalf("%+v", b.Rows)
	}
	if b.Level() != model.LevelAmber {
		t.Fatalf("level %v", b.Level())
	}
}

func TestTheOutputFileDecidesWhetherATaskStillRuns(t *testing.T) {
	stat := func(proj, session, id string) (Output, bool) {
		if proj != "p" || session != "s1" {
			t.Errorf("stat %s %s %s", proj, session, id)
		}
		switch id {
		case "fresh":
			return Output{MTime: ago(time.Minute), Last: "tick 7"}, true
		case "stale":
			return Output{MTime: ago(time.Hour), Last: "old"}, true
		}
		return Output{}, false
	}
	b := build([]Event{
		launch("s1", "fresh", "bash", ago(2*time.Hour)),
		launch("s1", "stale", "bash", ago(10*time.Minute)), // launched recently, but its file is stale: the file wins
		launch("s1", "agent1", "agent", ago(10*time.Minute)),
	}, alive, stat)
	byID := map[string]model.BgRow{}
	for _, r := range b.Rows {
		byID[r.ID] = r
	}
	if byID["fresh"].State != model.BgRunning || byID["fresh"].Output != "tick 7" || byID["fresh"].Last != ago(time.Minute) {
		t.Fatalf("%+v", byID["fresh"])
	}
	if byID["stale"].State != model.BgUnknown || byID["stale"].Output != "old" {
		t.Fatalf("%+v", byID["stale"])
	}
	if byID["agent1"].State != model.BgRunning {
		t.Fatalf("%+v", byID["agent1"])
	}
	// An agent's output is its transcript: its text is never shown.
	b = build([]Event{launch("s1", "a1", "agent", ago(time.Minute))}, alive, func(string, string, string) (Output, bool) {
		return Output{MTime: ago(time.Minute), Last: "SECRET transcript line"}, true
	})
	if b.Rows[0].Output != "" {
		t.Fatalf("%+v", b.Rows[0])
	}
}

func TestANotificationStatesTheEndOfATask(t *testing.T) {
	evs := []Event{
		launch("s1", "ok", "bash", ago(3*time.Hour)), note("s1", "ok", "bash", ClassFinished, ago(2*time.Hour)),
		launch("s1", "st", "agent", ago(3*time.Hour)), note("s1", "st", "agent", ClassStopped, ago(2*time.Hour)),
		launch("s1", "bad", "agent", ago(3*time.Hour)), {T: ago(time.Hour), Session: "s1", Proj: "p", Op: OpNotify, ID: "bad", Kind: "agent", Class: ClassFailed, Detail: "boom"},
		launch("s1", "old", "agent", ago(40*time.Hour)), {T: ago(30 * time.Hour), Session: "s1", Proj: "p", Op: OpNotify, ID: "old", Kind: "agent", Class: ClassFailed},
	}
	b := build(evs, alive, nil)
	if b.Finished != 1 || b.Stopped != 1 || b.Failed != 2 || b.Running+b.Unknown+b.Waiting != 0 || b.Sessions != 0 {
		t.Fatalf("%+v", b)
	}
	// A task that ended is not listed, except a failure of the last 24 hours.
	if len(b.Rows) != 1 || b.Rows[0].ID != "bad" || b.Rows[0].Detail != "boom" || b.Rows[0].Level() != model.LevelAmber {
		t.Fatalf("%+v", b.Rows)
	}
}

func TestAQuotaFailureIsRedForADayAndNotAfter(t *testing.T) {
	q := func(at int64) Event {
		return Event{T: at, Session: "s1", Proj: "p", Op: OpNotify, ID: "q", Kind: "agent", Class: ClassFailed, Quota: true, Detail: "hit your limit"}
	}
	b := build([]Event{launch("s1", "q", "agent", ago(3*time.Hour)), q(ago(2 * time.Hour))}, alive, nil)
	if len(b.Rows) != 1 || b.Rows[0].Why != model.BgQuota || b.Level() != model.LevelRed {
		t.Fatalf("%+v", b.Rows)
	}
	b = build([]Event{launch("s1", "q", "agent", ago(30*time.Hour)), q(ago(25 * time.Hour))}, alive, nil)
	if len(b.Rows) != 0 || b.Failed != 1 {
		t.Fatalf("%+v", b)
	}
}

func TestAWaitingAgentIsNotRunningAndFiveNoticesInAnHourAreAStorm(t *testing.T) {
	evs := []Event{launch("s1", "w", "agent", ago(5*time.Hour))}
	for i := range 4 {
		evs = append(evs, note("s1", "w", "agent", ClassWaiting, ago(time.Duration(40-i*10)*time.Minute)))
	}
	b := build(evs, alive, nil)
	if b.Waiting != 1 || b.Storms != 0 || b.Rows[0].State != model.BgWaiting || b.Rows[0].Notes != 4 || b.Rows[0].Why != "" {
		t.Fatalf("%+v", b)
	}
	evs = append(evs, note("s1", "w", "agent", ClassWaiting, ago(time.Minute)))
	b = build(evs, alive, nil)
	if b.Storms != 1 || b.Rows[0].Why != model.BgStorm || b.Level() != model.LevelRed {
		t.Fatalf("%+v", b)
	}
}

func TestStormNeedsFiveInsideAnHourAndTheLastWithinSixHours(t *testing.T) {
	n := now.Unix()
	at := func(offs ...int64) []int64 {
		out := make([]int64, len(offs))
		for i, o := range offs {
			out[i] = n - o
		}
		return out
	}
	if !storm(at(10, 5, 4, 3, 2), n) {
		t.Fatal("five close notices")
	}
	if storm(at(10, 5, 4, 3), n) {
		t.Fatal("four notices")
	}
	if storm(at(7200, 5400, 3000, 1000, 10), n) {
		t.Fatal("five notices over two hours")
	}
	if !storm(at(3610-10, 2000, 1000, 500, 10), n) { // spans 3600 s exactly
		t.Fatal("exactly one hour")
	}
	if storm(at(3611, 2000, 1000, 500, 10), n) { // spans 3601 s
		t.Fatal("one second over the hour")
	}
	if storm(at(6*3600+40, 6*3600+30, 6*3600+20, 6*3600+10, 6*3600+1), n) {
		t.Fatal("a storm that ended over six hours ago")
	}
	if !storm(at(6*3600+40, 6*3600+30, 6*3600+20, 6*3600+10, 6*3600), n) {
		t.Fatal("a storm that ended exactly six hours ago")
	}
	// The window slides: an early run followed by calm is still found.
	if !storm(at(9000, 8990, 8980, 8970, 8960, 100, 90), n) {
		t.Fatal("a run inside the keep window, followed by two later notices")
	}
	if storm(nil, n) {
		t.Fatal("no notice")
	}
}

func TestALongBashRedButAnOldAgentIsNot(t *testing.T) {
	fresh := func(string, string, string) (Output, bool) { return Output{MTime: ago(time.Minute)}, true }
	b := build([]Event{launch("s1", "l", "bash", ago(4*time.Hour+time.Minute)), launch("s1", "n", "bash", ago(4*time.Hour)),
		launch("s1", "ag", "agent", ago(9*time.Hour))}, alive, fresh)
	got := map[string]string{}
	for _, r := range b.Rows {
		got[r.ID] = r.Why
	}
	if got["l"] != model.BgLong || got["n"] != "" || got["ag"] != "" {
		t.Fatalf("%v", got)
	}
}

func TestAnIdleSessionWithAnOpenTaskIsStuckAfterAnHour(t *testing.T) {
	idle := map[string]Session{"s1": {Idle: true}}
	b := build([]Event{launch("s1", "a", "agent", ago(3*time.Hour)), launch("s1", "b", "agent", ago(time.Hour))}, idle, nil)
	got := map[string]string{}
	for _, r := range b.Rows {
		got[r.ID] = r.Why
	}
	if got["a"] != model.BgStuck || got["b"] != "" {
		t.Fatalf("%v", got)
	}
	// The same task in a session that is busy is not stuck.
	b = build([]Event{launch("s1", "a", "agent", ago(3*time.Hour))}, alive, nil)
	if b.Rows[0].Why != "" {
		t.Fatalf("%+v", b.Rows[0])
	}
}

func TestATaskOfADeadSessionIsOrphanedAndWithoutARegistryNothingIsJudgedSo(t *testing.T) {
	evs := []Event{launch("gone", "o", "bash", ago(time.Minute))}
	b := build(evs, alive, nil)
	if b.Orphaned != 1 || b.Rows[0].State != model.BgOrphaned || b.Rows[0].Level() != model.LevelAmber || b.Sessions != 1 || b.NoRegistry {
		t.Fatalf("%+v", b)
	}
	b = build(evs, nil, nil)
	if b.Orphaned != 0 || b.Running != 1 || !b.NoRegistry || b.Cell.State != model.Partial || !strings.Contains(b.Cell.Reason, "registry") {
		t.Fatalf("%+v", b)
	}
	// A waiting task of a dead session is orphaned too; a finished one keeps its end.
	b = build([]Event{launch("gone", "w", "agent", ago(time.Hour)), note("gone", "w", "agent", ClassWaiting, ago(time.Minute)),
		launch("gone", "f", "agent", ago(time.Hour)), note("gone", "f", "agent", ClassFinished, ago(time.Minute))}, alive, nil)
	if b.Orphaned != 1 || b.Finished != 1 {
		t.Fatalf("%+v", b)
	}
}

func TestUnreadableTranscriptsMakeTheCellPartialAndBothReasonsAreSaid(t *testing.T) {
	b := Build(Input{Now: now, Scanned: true, Unreadable: 3, Sessions: alive})
	if b.Cell.State != model.Partial || !strings.Contains(b.Cell.Reason, "3 transcripts") || strings.Contains(b.Cell.Reason, ";") {
		t.Fatalf("%+v", b.Cell)
	}
	b = Build(Input{Now: now, Scanned: true, Unreadable: 3})
	if !strings.Contains(b.Cell.Reason, "3 transcripts") || !strings.Contains(b.Cell.Reason, "; the session registry") {
		t.Fatalf("%+v", b.Cell)
	}
	if b = Build(Input{Now: now, Scanned: true, Sessions: alive}); b.Cell.State != model.Measured || b.Level() != model.LevelGreen {
		t.Fatalf("%+v", b)
	}
}

func TestEventsOutsideTheWindowOrWithoutAnIdentityAreIgnoredAndOrderIsByTime(t *testing.T) {
	evs := []Event{
		note("s1", "x", "bash", ClassFinished, ago(time.Hour)), // arrives first in the list, happened last
		launch("s1", "x", "bash", ago(2*time.Hour)),
		launch("s1", "old", "bash", ago(49*time.Hour)),
		launch("s1", "", "bash", ago(time.Minute)),
		launch("", "noses", "bash", ago(time.Minute)),
		{T: ago(time.Minute), Session: "s1", ID: "np", Op: OpNotify, Kind: "bash", Class: ClassWaiting}, // a notice with no launch and no project
	}
	b := build(evs, alive, nil)
	if b.Finished != 1 || b.Waiting != 1 || len(b.Rows) != 1 || b.Rows[0].ID != "np" {
		t.Fatalf("%+v", b)
	}
	// The input is not reordered.
	if evs[0].ID != "x" || evs[0].Op != OpNotify {
		t.Fatal("the caller's slice was sorted")
	}
}

func TestRowsAreWorstFirstThenNewestAndCapped(t *testing.T) {
	idle := map[string]Session{"s1": {}, "s2": {Idle: true}}
	evs := []Event{
		launch("s1", "green", "agent", ago(10*time.Minute)),
		launch("s1", "amber", "bash", ago(3*time.Hour)), // unknown
		launch("s1", "amber2", "bash", ago(2*time.Hour)),
		launch("s2", "red", "agent", ago(5*time.Hour)), // stuck: its session is idle
	}
	b := build(evs, idle, nil)
	var ids []string
	for _, r := range b.Rows {
		ids = append(ids, r.ID)
	}
	if strings.Join(ids, ",") != "red,amber2,amber,green" {
		t.Fatalf("%v", ids)
	}
	var many []Event
	for i := range model.MaxBgRows + 7 {
		many = append(many, launch("s1", "t"+strings.Repeat("a", i%5)+string(rune('a'+i%26))+string(rune('a'+i/26)), "agent", ago(time.Minute)))
	}
	b = build(many, alive, nil)
	if len(b.Rows) != model.MaxBgRows || b.Hidden != 7 || b.Running != model.MaxBgRows+7 {
		t.Fatalf("%d rows, hidden %d, running %d", len(b.Rows), b.Hidden, b.Running)
	}
}

func TestOneTaskOfTwoSessionsWithTheSameIDAreTwoTasks(t *testing.T) {
	b := build([]Event{launch("s1", "same", "bash", ago(time.Minute)), launch("s2", "same", "bash", ago(time.Minute))},
		map[string]Session{"s1": {}, "s2": {}}, nil)
	if b.Running != 2 || b.Sessions != 2 {
		t.Fatalf("%+v", b)
	}
}
