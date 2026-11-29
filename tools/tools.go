// Package tools builds the Diagnostics tab's tools view: the Go programs installed
// in a bin directory, judged by go-fleettools/staletools used as a library (never as
// a program): staleness for the toolchain and the release each was built from,
// sumverify for whether sum.golang.org confirms the module it was built from.
//
// Both reach the network (the module proxy, the checksum database), so a Runner
// does the work on its own goroutine, far apart, and the snapshots only read its
// last answer. A tool whose file did not change since a pass that gave it a final
// verdict is not hashed again.
package tools

import (
	"context"
	"errors"
	"go/version"
	"io/fs"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"time"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-fleettools/staletools/staleness"
	"github.com/go-fleettools/staletools/sumverify"
)

// RefreshEvery is how often Run measures again: the proxy answers are cached for
// six hours by staletools, and only a changed file is hashed again.
const RefreshEvery = 5 * time.Minute

// workers bounds the files hashed at once.
const workers = 4

// Engine measures the installed tools. The func fields are the seams a test
// replaces; Config fills them with staletools.
type Engine struct {
	Dir     string // the directory scanned
	Display string // how the user writes it (~/.local/bin)
	Want    string // the toolchain the others are compared with

	Scan     func(dirs []string) ([]staleness.Binary, error)
	Releases func(ctx context.Context, modules []string) map[string]staleness.Release
	Verify   func(path string) (sumverify.Result, error)
	Now      func() time.Time

	mu   sync.Mutex
	memo map[string]memoEntry
}

type memoEntry struct {
	size int64
	mod  time.Time
	res  sumverify.Result
}

// New is the production engine over dir: scanning with staletools' bounds, the
// module proxy from GOPROXY, the checksum database with its own key and durable
// files under cacheDir.
func New(dir, display, cacheDir string) *Engine {
	proxy := staleness.ProxyFromEnv()
	v := &sumverify.Verifier{
		Source:   sumverify.NewDBSource(sumverify.NewOps(filepath.Join(cacheDir, "sumdb"))),
		CacheDir: filepath.Join(cacheDir, "verdicts"),
	}
	return &Engine{
		Dir: dir, Display: display, Want: runtime.Version(),
		Scan: staleness.Scan,
		Releases: func(ctx context.Context, mods []string) map[string]staleness.Release {
			return staleness.Latest(ctx, mods, proxy)
		},
		Verify: v.Verify,
		Now:    time.Now,
	}
}

// View measures the directory now.
func (e *Engine) View(ctx context.Context) *model.Tools {
	now := e.Now()
	t := &model.Tools{At: now.Unix(), Dir: e.Display, Want: e.Want}
	bins, err := e.Scan([]string{e.Dir})
	if err != nil {
		t.Cell = model.Cell{State: model.NotMeasured, Reason: cause(err)}
		return t
	}
	rels := e.Releases(ctx, modulesOf(bins))
	results := e.verifyAll(ctx, bins)
	t.Cell.State = model.Measured
	for i, b := range bins {
		res := results[i]
		row := model.ToolRow{
			Name: b.Name, Sum: string(res.Verdict), Why: res.Detail, GoVersion: b.GoVersion, ReadsSource: b.ReadsSource,
		}
		if res.Verdict == "" { // the file could not be read: never a verdict
			row.Sum, row.Why = model.SumUnverified, "could not be read: "+res.Detail
		}
		row.ToolchainBehind = b.ReadsSource && version.Compare(b.GoVersion, e.Want) < 0
		v := staleness.Judge(b, rels[b.Module])
		row.Release, row.Installed, row.Latest, row.Behind = v.State.String(), v.Installed, v.Latest, v.Behind
		switch row.Sum {
		case model.SumVerified:
			t.Verified++
		case model.SumMismatch:
			t.Mismatch++
		case model.SumUnverified:
			t.Unverified++
		case model.SumNoSum:
			t.NoSum++
		case model.SumNotGo:
			t.NotGo++
		}
		if row.ToolchainBehind {
			t.ToolchainBehind++
		}
		switch row.Release {
		case model.RelBehind:
			t.ReleaseBehind++
		case model.RelNotMeasured:
			t.ReleaseUnread++
		}
		if row.Level() != model.LevelGreen {
			t.Rows = append(t.Rows, row)
		}
	}
	sort.SliceStable(t.Rows, func(i, j int) bool {
		if li, lj := t.Rows[i].Level(), t.Rows[j].Level(); li != lj {
			return li > lj // red before amber
		}
		return t.Rows[i].Name < t.Rows[j].Name
	})
	return t
}

// modulesOf lists the modules the proxy can be asked about: the ones installed
// from a release.
func modulesOf(bins []staleness.Binary) []string {
	var out []string
	for _, b := range bins {
		if !b.BuiltLocally() {
			out = append(out, b.Module)
		}
	}
	return out
}

// verifyAll gives the verdict of each binary, at most `workers` at a time.
func (e *Engine) verifyAll(ctx context.Context, bins []staleness.Binary) []sumverify.Result {
	out := make([]sumverify.Result, len(bins))
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i, b := range bins {
		if ctx.Err() != nil {
			out[i] = sumverify.Result{Detail: ctx.Err().Error()}
			continue
		}
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			out[i] = e.verify(b)
		}()
	}
	wg.Wait()
	return out
}

// verify is the verdict of one binary: remembered while its size and time are
// those of a pass that reached a final verdict (VERIFIED, NOSUM, NOTGO). An
// UNVERIFIED or MISMATCH one is asked again at every pass.
func (e *Engine) verify(b staleness.Binary) sumverify.Result {
	path := filepath.Join(b.Dir, b.Name)
	e.mu.Lock()
	m, ok := e.memo[path]
	e.mu.Unlock()
	if ok && m.size == b.Size && m.mod.Equal(b.ModTime) {
		return m.res
	}
	res, err := e.Verify(path)
	if err != nil {
		return sumverify.Result{Path: path, Detail: cause(err)}
	}
	switch res.Verdict {
	case sumverify.Verified, sumverify.NoSum, sumverify.NotGo:
		e.mu.Lock()
		if e.memo == nil {
			e.memo = map[string]memoEntry{}
		}
		e.memo[path] = memoEntry{size: b.Size, mod: b.ModTime, res: res}
		e.mu.Unlock()
	}
	return res
}

// cause is err without the path it names: the reason is shown on screen.
func cause(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// Runner keeps the latest view of an Engine.
type Runner struct {
	Eng *Engine
	// Every is the time between two passes; 0 means RefreshEvery.
	Every time.Duration

	mu   sync.Mutex
	last *model.Tools
}

// Step measures now.
func (r *Runner) Step(ctx context.Context) {
	v := r.Eng.View(ctx)
	r.mu.Lock()
	r.last = v
	r.mu.Unlock()
}

// Run steps now and then every RefreshEvery until ctx ends.
func (r *Runner) Run(ctx context.Context) {
	r.Step(ctx)
	every := r.Every
	if every <= 0 {
		every = RefreshEvery
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			r.Step(ctx)
		}
	}
}

// Latest is the last view, nil before the first step ended.
func (r *Runner) Latest() *model.Tools {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last
}

// Source adds the latest tools view to the snapshots of an inner source.
type Source struct {
	Inner interface{ Snapshot() model.Snapshot }
	Run   *Runner
}

// Snapshot is the inner snapshot with the Tools view attached.
func (s Source) Snapshot() model.Snapshot {
	snap := s.Inner.Snapshot()
	snap.Tools = s.Run.Latest()
	return snap
}
