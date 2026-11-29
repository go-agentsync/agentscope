package clones

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-gitsafe/gitsafe/clonestate"
)

var t0 = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

const root = "/ws"

func st(path, kind, branch, upstream, verdict string) clonestate.State {
	return clonestate.State{Path: root + "/" + path, Kind: kind, Branch: branch, Upstream: upstream, Verdict: verdict, Why: "why-" + path}
}

func fake(states []clonestate.State, un clonestate.Unread, err error) *Engine {
	return &Engine{
		Root: root, Display: "~/ws",
		Scan: func(ctx context.Context, r string, o clonestate.Options) ([]clonestate.State, clonestate.Unread, error) {
			return states, un, err
		},
		Now: func() time.Time { return t0 },
	}
}

func TestViewCountsEveryVerdictAndKeepsTheRowsThatAreNotGreen(t *testing.T) {
	ahead := st("ahead", "clone", "feat", "origin/feat", clonestate.Current)
	ahead.Ahead = 2
	dirty := st("dirty", "clone", "main", "origin/main", clonestate.Dirty)
	dirty.Dirty, dirty.Untracked = 3, 1
	behind := st("behind", "clone", "main", "origin/main", clonestate.Behind)
	behind.Behind = 4
	states := []clonestate.State{
		st("ok", "clone", "main", "origin/main", clonestate.Current),
		dirty, behind, ahead,
		st("wt-orphan", "worktree", "x", "", clonestate.OrphanWorktree),
		st("old", "clone", "main", "origin/main", clonestate.Stale),
		st("huh", "clone", "main", "origin/main", clonestate.Unknown),
		st("local", "clone", "topic", "", clonestate.Current),
		st("detached", "worktree", "", "", clonestate.Current), // no branch: nothing to track
		st("cred", "clone", "main", "origin/main", clonestate.Current),
	}
	un := clonestate.Unread{CredentialURLs: []string{root + "/cred"}, Elapsed: 1500 * time.Millisecond, Scanned: len(states)}
	v := fake(states, un, nil).View(context.Background())
	if v.Cell.State != model.Measured || v.At != t0.Unix() || v.Root != "~/ws" || v.ElapsedMs != 1500 {
		t.Fatalf("%+v", v)
	}
	if v.Total != 10 || v.Current != 5 || v.Behind != 1 || v.Dirty != 1 || v.Orphan != 1 || v.Stale != 1 || v.Unknown != 1 || v.Worktree != 2 {
		t.Errorf("counts %+v", v)
	}
	if v.Ahead != 1 || v.NoUpstream != 1 || v.Credentials != 1 || v.Unread() != 0 {
		t.Errorf("ahead %d, no upstream %d, credentials %d", v.Ahead, v.NoUpstream, v.Credentials)
	}
	var names []string
	for _, r := range v.Rows {
		names = append(names, r.Path)
	}
	// red first (by path), then amber (by path); the green ones are not listed.
	want := []string{"ahead", "cred", "wt-orphan", "behind", "dirty", "huh", "local", "old"}
	if fmt.Sprint(names) != fmt.Sprint(want) {
		t.Fatalf("rows %v, want %v", names, want)
	}
	if r := v.Rows[0]; r.Ahead != 2 || r.Level() != model.LevelRed || r.Why != "why-ahead" {
		t.Errorf("ahead: %+v", r)
	}
	if r := v.Rows[1]; !r.Credential {
		t.Errorf("cred: %+v", r)
	}
	if r := v.Rows[4]; r.Dirty != 3 || r.Untracked != 1 {
		t.Errorf("dirty: %+v", r)
	}
	if r := v.Rows[6]; !r.NoUpstream {
		t.Errorf("local: %+v", r)
	}
	if v.Level() != model.LevelRed {
		t.Errorf("level %v", v.Level())
	}
}

func TestACleanWorkspaceIsGreenAndListsNothing(t *testing.T) {
	v := fake([]clonestate.State{st("a", "clone", "main", "origin/main", clonestate.Current)}, clonestate.Unread{}, nil).View(context.Background())
	if v.Total != 1 || len(v.Rows) != 0 || v.Level() != model.LevelGreen || v.Cell.State != model.Measured {
		t.Fatalf("%+v", v)
	}
}

func TestAScanThatSawNotEverythingIsPartialNeverGreen(t *testing.T) {
	states := []clonestate.State{st("a", "clone", "main", "origin/main", clonestate.Current)}
	for name, c := range map[string]struct {
		un     clonestate.Unread
		err    error
		reason string
	}{
		"timeout": {clonestate.Unread{TimedOut: []string{"x"}}, nil, "some repositories could not be read"},
		"escaped": {clonestate.Unread{Escaped: []string{"x"}}, nil, "some repositories could not be read"},
		"failed":  {clonestate.Unread{Failed: []string{"x: boom"}}, nil, "some repositories could not be read"},
		"capped":  {clonestate.Unread{Capped: true}, nil, "the repository cap was reached"},
		"ctx":     {clonestate.Unread{}, context.Canceled, "the scan was interrupted: context canceled"},
	} {
		v := fake(states, c.un, c.err).View(context.Background())
		if v.Cell.State != model.Partial || v.Cell.Reason != c.reason || v.Level() != model.LevelAmber {
			t.Errorf("%s: %+v level %v", name, v.Cell, v.Level())
		}
	}
	v := fake(states, clonestate.Unread{TimedOut: []string{"a", "b"}, Escaped: []string{"c"}, Failed: []string{"d"}, Capped: true}, nil).View(context.Background())
	if v.TimedOut != 2 || v.Escaped != 1 || v.Failed != 1 || !v.Capped || v.Unread() != 4 {
		t.Errorf("%+v", v)
	}
}

func TestAScanThatCannotStartIsNotMeasuredWithItsReason(t *testing.T) {
	v := fake(nil, clonestate.Unread{}, errors.New("clonestate: root: no such file\nsecond line")).View(context.Background())
	if v.Cell.State != model.NotMeasured || v.Cell.Reason != "the clones could not be scanned: clonestate: root: no such file" ||
		v.Total != 0 || v.Level() != model.LevelGrey {
		t.Fatalf("%+v", v)
	}
}

func TestRowsAreBoundedAndTheRestIsCounted(t *testing.T) {
	var states []clonestate.State
	for i := 0; i < model.MaxCloneRows+25; i++ {
		states = append(states, st(fmt.Sprintf("d%03d", i), "clone", "main", "origin/main", clonestate.Dirty))
	}
	v := fake(states, clonestate.Unread{}, nil).View(context.Background())
	if len(v.Rows) != model.MaxCloneRows || v.Hidden != 25 || v.Dirty != model.MaxCloneRows+25 {
		t.Fatalf("%d rows, %d hidden, %d dirty", len(v.Rows), v.Hidden, v.Dirty)
	}
}

func TestAPathOutsideTheRootIsShownByItsName(t *testing.T) {
	e := fake(nil, clonestate.Unread{}, nil)
	e.Root = "rel/root" // a relative root cannot be made relative to an absolute path
	if got := e.rel("/abs/elsewhere/repo"); got != "repo" {
		t.Errorf("%q", got)
	}
	if got := e.rel("rel/root"); got != "root" {
		t.Errorf("the root itself: %q", got)
	}
	e.Root = "/ws"
	if got := e.rel("/ws/org/repo"); got != "org/repo" { // below the root: the path from it
		t.Errorf("%q", got)
	}
	if got := e.rel("/other/place/repo"); got != "repo" { // above the root: never "../.."
		t.Errorf("%q", got)
	}
}

func TestNewScansARealWorkspaceWithGit(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	repo := filepath.Join(dir, "proj")
	run := func(args ...string) {
		t.Helper()
		c := exec.Command(git, append([]string{"-C", repo}, args...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@e")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	run("init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "f")
	run("commit", "-q", "-m", "one")
	if err := os.WriteFile(filepath.Join(repo, "g"), []byte("y"), 0o644); err != nil { // untracked: dirty
		t.Fatal(err)
	}
	e := New(dir, "~/ws")
	v := e.View(context.Background())
	if v.Cell.State != model.Measured || v.Total != 1 || v.Dirty != 1 || len(v.Rows) != 1 || v.Rows[0].Path != "proj" || !v.Rows[0].NoUpstream {
		t.Fatalf("%+v", v)
	}
	if e.Opt.Cache == nil || e.Opt.Timeout != RepoTimeout || e.Opt.Concurrency != 4 {
		t.Errorf("%+v", e.Opt)
	}
	// An absent root is not measured, with the reason and without the path.
	v = New(filepath.Join(dir, "absent"), "~/ws").View(context.Background())
	if v.Cell.State != model.NotMeasured || v.Total != 0 {
		t.Fatalf("%+v", v)
	}
}

type inner struct{}

func (inner) Snapshot() model.Snapshot { return model.Snapshot{ContextWindow: 7} }

func TestRunnerKeepsTheLatestViewAndTheSourceAttachesIt(t *testing.T) {
	r := &Runner{Eng: fake([]clonestate.State{st("a", "clone", "main", "origin/main", clonestate.Current)}, clonestate.Unread{}, nil)}
	src := Source{Inner: inner{}, Run: r}
	if s := src.Snapshot(); s.Clones != nil || s.ContextWindow != 7 {
		t.Fatalf("before the first pass the view is nil: %+v", s.Clones)
	}
	r.Step(context.Background())
	if s := src.Snapshot(); s.Clones == nil || s.Clones.Total != 1 {
		t.Fatalf("%+v", s.Clones)
	}
}

func TestRunDefaultsItsPeriodToRefreshEvery(t *testing.T) {
	r := &Runner{Eng: fake(nil, clonestate.Unread{}, nil)} // Every unset
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.Run(ctx) // one pass, then the cancelled context ends it
	if r.Latest() == nil {
		t.Fatal("no first pass")
	}
}

func TestRunStepsAtOnceThenStopsWithItsContext(t *testing.T) {
	var passes int32
	e := fake(nil, clonestate.Unread{}, nil)
	e.Scan = func(context.Context, string, clonestate.Options) ([]clonestate.State, clonestate.Unread, error) {
		passes++
		return nil, clonestate.Unread{}, nil
	}
	r := &Runner{Eng: e, Every: time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	deadline := time.After(5 * time.Second)
	for r.Latest() == nil {
		select {
		case <-deadline:
			t.Fatal("no first pass")
		case <-time.After(time.Millisecond):
		}
	}
	time.Sleep(20 * time.Millisecond) // a few ticks
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
	if passes < 2 {
		t.Errorf("%d passes: no periodic one", passes)
	}
}
