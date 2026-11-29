package tools

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-fleettools/staletools/staleness"
	"github.com/go-fleettools/staletools/sumverify"
)

var t0 = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

func bin(name, mod, ver, sum, goVer string, readsSource bool) staleness.Binary {
	return staleness.Binary{Name: name, Dir: "/bin", Module: mod, ModVersion: ver, Sum: sum, GoVersion: goVer,
		ReadsSource: readsSource, ModTime: t0, Size: 10}
}

// fake is an engine whose three outside worlds are replaced.
func fake(bins []staleness.Binary, verdicts map[string]sumverify.Verdict) (*Engine, *atomic.Int32) {
	var verifies atomic.Int32
	return &Engine{
		Dir: "/bin", Display: "~/.local/bin", Want: "go1.27.4",
		Scan: func(dirs []string) ([]staleness.Binary, error) { return bins, nil },
		Releases: func(ctx context.Context, mods []string) map[string]staleness.Release {
			return map[string]staleness.Release{
				"m/behind":  {Mod: "m/behind", Latest: "v1.3.0", Versions: []string{"v1.0.0", "v1.1.0", "v1.2.0", "v1.3.0"}},
				"m/current": {Mod: "m/current", Latest: "v1.0.0", Versions: []string{"v1.0.0"}},
			}
		},
		Verify: func(path string) (sumverify.Result, error) {
			verifies.Add(1)
			v, ok := verdicts[filepath.Base(path)]
			if !ok {
				return sumverify.Result{Path: path}, &fs.PathError{Op: "open", Path: path, Err: fs.ErrPermission}
			}
			return sumverify.Result{Path: path, Verdict: v, Detail: "d-" + filepath.Base(path)}, nil
		},
		Now: func() time.Time { return t0 },
	}, &verifies
}

func TestViewCountsEveryVerdictAndKeepsTheRowsThatAreNotGreen(t *testing.T) {
	bins := []staleness.Binary{
		bin("ok", "m/current", "v1.0.0", "h1:x", "go1.27.4", false),
		bin("old", "m/behind", "v1.1.0", "h1:x", "go1.27.4", false),
		bin("tree", "m/tree", "(devel)", "", "go1.27.4", false),
		bin("bad", "m/current", "v1.0.0", "h1:x", "go1.27.4", false),
		bin("unv", "m/current", "v1.0.0", "h1:x", "go1.27.4", false),
		bin("dead", "m/current", "v1.0.0", "h1:x", "go1.26.2", true),
		bin("newer", "m/current", "v1.0.0", "h1:x", "go1.27.9", true),
		bin("script", "m/current", "v1.0.0", "h1:x", "go1.27.4", false),
		bin("proxyless", "m/unknown", "v1.0.0", "h1:x", "go1.27.4", false),
	}
	e, _ := fake(bins, map[string]sumverify.Verdict{
		"ok": sumverify.Verified, "old": sumverify.Verified, "tree": sumverify.NoSum, "bad": sumverify.Mismatch,
		"unv": sumverify.Unverified, "dead": sumverify.Verified, "newer": sumverify.Verified,
		"script": sumverify.NotGo, "proxyless": sumverify.Verified,
	})
	v := e.View(context.Background())
	if v.Cell.State != model.Measured || v.At != t0.Unix() || v.Dir != "~/.local/bin" || v.Want != "go1.27.4" {
		t.Fatalf("%+v", v)
	}
	if v.Verified != 5 || v.Mismatch != 1 || v.Unverified != 1 || v.NoSum != 1 || v.NotGo != 1 || v.Total() != 9 {
		t.Errorf("counts %+v", v)
	}
	if v.ToolchainBehind != 1 || v.ReleaseBehind != 1 || v.ReleaseUnread != 1 {
		t.Errorf("toolchain %d, release behind %d, unread %d", v.ToolchainBehind, v.ReleaseBehind, v.ReleaseUnread)
	}
	var names []string
	for _, r := range v.Rows {
		names = append(names, r.Name)
	}
	// red first (by name), then amber (by name); green rows are not listed.
	want := []string{"bad", "unv", "dead", "old", "tree"}
	if len(names) != len(want) {
		t.Fatalf("rows %v", names)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("rows %v, want %v", names, want)
		}
	}
	if r := v.Rows[3]; r.Release != model.RelBehind || r.Behind != 2 || r.Installed != "v1.1.0" || r.Latest != "v1.3.0" {
		t.Errorf("old: %+v", r)
	}
	if r := v.Rows[2]; !r.ToolchainBehind || !r.ReadsSource {
		t.Errorf("dead: %+v", r)
	}
	if r := v.Rows[4]; r.Release != model.RelBuiltLocally || r.Why == "" {
		t.Errorf("tree: %+v", r)
	}
	if v.Level() != model.LevelRed {
		t.Errorf("level %v", v.Level())
	}
}

func TestAFileThatCannotBeReadIsUnverifiedNeverGreen(t *testing.T) {
	e, _ := fake([]staleness.Binary{bin("x", "m/current", "v1.0.0", "h1:x", "go1.27.4", false)}, nil)
	v := e.View(context.Background())
	if v.Unverified != 1 || v.Verified != 0 || len(v.Rows) != 1 || v.Rows[0].Sum != model.SumUnverified {
		t.Fatalf("%+v", v)
	}
	if got := v.Rows[0].Why; got != "could not be read: permission denied" {
		t.Errorf("why %q (the path must not be shown)", got)
	}
}

func TestAScanThatFailsIsNotMeasuredWithItsReason(t *testing.T) {
	e, _ := fake(nil, nil)
	e.Scan = func([]string) ([]staleness.Binary, error) {
		return nil, &fs.PathError{Op: "open", Path: "/secret/bin", Err: fs.ErrPermission}
	}
	v := e.View(context.Background())
	if v.Cell.State != model.NotMeasured || v.Cell.Reason != "permission denied" || v.Total() != 0 || v.Level() != model.LevelGrey {
		t.Fatalf("%+v", v)
	}
	e.Scan = func([]string) ([]staleness.Binary, error) { return nil, errors.New("boom") }
	if v := e.View(context.Background()); v.Cell.Reason != "boom" {
		t.Errorf("reason %q", v.Cell.Reason)
	}
}

func TestFinalVerdictsAreRememberedWhileTheFileIsUnchanged(t *testing.T) {
	bins := []staleness.Binary{
		bin("ok", "m/current", "v1.0.0", "h1:x", "go1.27.4", false),
		bin("tree", "m/tree", "(devel)", "", "go1.27.4", false),
		bin("script", "m/current", "v1.0.0", "h1:x", "go1.27.4", false),
		bin("unv", "m/current", "v1.0.0", "h1:x", "go1.27.4", false),
		bin("bad", "m/current", "v1.0.0", "h1:x", "go1.27.4", false),
	}
	e, n := fake(bins, map[string]sumverify.Verdict{
		"ok": sumverify.Verified, "tree": sumverify.NoSum, "script": sumverify.NotGo, "unv": sumverify.Unverified, "bad": sumverify.Mismatch,
	})
	e.View(context.Background())
	if n.Load() != 5 {
		t.Fatalf("first pass: %d verifications", n.Load())
	}
	e.View(context.Background())
	if n.Load() != 5+2 { // only the unverified and the mismatching one are asked again
		t.Fatalf("second pass: %d verifications in all", n.Load())
	}
	// A file that changed is judged again.
	bins[0].Size++
	e.View(context.Background())
	if n.Load() != 5+2+3 {
		t.Fatalf("third pass: %d verifications in all", n.Load())
	}
	bins[1].ModTime = t0.Add(time.Hour)
	e.View(context.Background())
	if n.Load() != 5+2+3+3 {
		t.Fatalf("fourth pass: %d verifications in all", n.Load())
	}
}

func TestACancelledPassAsksNothingMore(t *testing.T) {
	e, n := fake([]staleness.Binary{bin("ok", "m/current", "v1.0.0", "h1:x", "go1.27.4", false)}, map[string]sumverify.Verdict{"ok": sumverify.Verified})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	v := e.View(ctx)
	if n.Load() != 0 || v.Unverified != 1 || v.Verified != 0 {
		t.Fatalf("verifications %d, %+v", n.Load(), v)
	}
}

func TestCauseDropsThePath(t *testing.T) {
	if got := cause(&fs.PathError{Op: "open", Path: "/a/b", Err: fs.ErrNotExist}); got != "file does not exist" {
		t.Errorf("%q", got)
	}
	if got := cause(errors.New("plain")); got != "plain" {
		t.Errorf("%q", got)
	}
}

func TestNewMeasuresAnAbsentDirectoryWithoutTheNetwork(t *testing.T) {
	dir := t.TempDir()
	e := New(filepath.Join(dir, "absent"), "~/.local/bin", filepath.Join(dir, "cache"))
	if e.Scan == nil || e.Releases == nil || e.Verify == nil || e.Want == "" {
		t.Fatalf("%+v", e)
	}
	v := e.View(context.Background())
	if v.Cell.State != model.Measured || v.Total() != 0 || len(v.Rows) != 0 {
		t.Fatalf("%+v", v)
	}
}

type inner struct{}

func (inner) Snapshot() model.Snapshot { return model.Snapshot{ContextWindow: 7} }

func TestRunnerKeepsTheLatestViewAndTheSourceAttachesIt(t *testing.T) {
	e, _ := fake([]staleness.Binary{bin("ok", "m/current", "v1.0.0", "h1:x", "go1.27.4", false)}, map[string]sumverify.Verdict{"ok": sumverify.Verified})
	r := &Runner{Eng: e}
	src := Source{Inner: inner{}, Run: r}
	if s := src.Snapshot(); s.Tools != nil || s.ContextWindow != 7 {
		t.Fatalf("before the first pass the view is nil: %+v", s.Tools)
	}
	r.Step(context.Background())
	if s := src.Snapshot(); s.Tools == nil || s.Tools.Verified != 1 {
		t.Fatalf("%+v", s.Tools)
	}
}

func TestRunStepsAtOnceThenStopsWithItsContext(t *testing.T) {
	e, n := fake([]staleness.Binary{bin("unv", "m/current", "v1.0.0", "h1:x", "go1.27.4", false)}, map[string]sumverify.Verdict{"unv": sumverify.Unverified})
	r := &Runner{Eng: e, Every: time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	deadline := time.After(5 * time.Second)
	for n.Load() < 3 { // the first pass, then two ticks (the unverified tool is asked again each time)
		select {
		case <-deadline:
			t.Fatal("no periodic pass")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
	if r.Latest() == nil {
		t.Error("no view")
	}
}
