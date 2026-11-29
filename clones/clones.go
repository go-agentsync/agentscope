// Package clones builds the Diagnostics tab's clones view: the git clones and linked
// worktrees under one root, judged by go-gitsafe/gitsafe's clonestate used as a
// library. clonestate reads local facts only (it never fetches), at about five git
// processes per repository, so a Runner scans on its own goroutine and the snapshots
// only read its last answer. The cost is bounded three ways: four repositories at
// once, a timeout per repository, and clonestate's cache, which answers again from
// memory while the repository's HEAD, index, reflog, FETCH_HEAD and packed refs are
// unchanged and for at most its MaxAge.
package clones

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-gitsafe/gitsafe/clonestate"
)

// RefreshEvery is how often Run scans again. A tracked file edited in a clean
// clone touches none of the files the cache keys on, so the cache's MaxAge is what
// lets it turn dirty: the two are chosen together. Measured on the real workspace
// (13737 repositories and worktrees): a cold pass took 456 s at a load of about 70,
// so a period of a minute would keep git running without a pause; ten minutes
// leaves room.
const RefreshEvery = 10 * time.Minute

// CacheAge is the longest a clone's judgement is reused. It must exceed a pass
// (else the cache never answers: the entries of a pass are all older than the age
// when the next one reaches them), so a change to a tracked file of a clean clone
// is seen within this time.
const CacheAge = 15 * time.Minute

// RepoTimeout bounds the git work on one repository.
const RepoTimeout = 10 * time.Second

// Engine scans a root. Scan and Now are the seams a test replaces.
type Engine struct {
	Root    string // absolute
	Display string // how the user writes it
	Opt     clonestate.Options

	Scan func(ctx context.Context, root string, opt clonestate.Options) ([]clonestate.State, clonestate.Unread, error)
	Now  func() time.Time
}

// New is the production engine over root: clonestate's defaults (four workers, four
// directory levels), a per-repository timeout and a cache shared by every pass.
func New(root, display string) *Engine {
	return &Engine{
		Root: root, Display: display,
		Opt:  clonestate.Options{Concurrency: 4, Timeout: RepoTimeout, Cache: &clonestate.Cache{MaxAge: CacheAge}},
		Scan: clonestate.Scan,
		Now:  time.Now,
	}
}

// View scans now.
func (e *Engine) View(ctx context.Context) *model.Clones {
	c := &model.Clones{At: e.Now().Unix(), Root: e.Display}
	states, un, err := e.Scan(ctx, e.Root, e.Opt)
	if err != nil && len(states) == 0 {
		c.Cell = model.Cell{State: model.NotMeasured, Reason: "the clones could not be scanned: " + shortErr(err)}
		return c
	}
	c.ElapsedMs = un.Elapsed.Milliseconds()
	c.TimedOut, c.Escaped, c.Failed, c.Capped = len(un.TimedOut), len(un.Escaped), len(un.Failed), un.Capped
	c.Cell.State = model.Measured
	if c.Unread() > 0 || c.Capped || err != nil {
		c.Cell.State = model.Partial
		c.Cell.Reason = partialReason(c, err)
	}
	cred := map[string]bool{}
	for _, p := range un.CredentialURLs {
		cred[p] = true
	}
	var rows []model.CloneRow
	for _, s := range states {
		c.Total++
		if s.Kind == clonestate.KindWorktree {
			c.Worktree++
		}
		switch s.Verdict {
		case clonestate.Current:
			c.Current++
		case clonestate.Behind:
			c.Behind++
		case clonestate.Dirty:
			c.Dirty++
		case clonestate.OrphanWorktree:
			c.Orphan++
		case clonestate.Stale:
			c.Stale++
		default:
			c.Unknown++
		}
		row := model.CloneRow{
			Path: e.rel(s.Path), Kind: s.Kind, Branch: s.Branch, Verdict: s.Verdict, Ahead: s.Ahead, Behind: s.Behind,
			Dirty: s.Dirty, Untracked: s.Untracked, Credential: cred[s.Path], Why: s.Why,
		}
		// A detached HEAD has no branch to track: only a branch without upstream is
		// worth saying so about.
		row.NoUpstream = s.Branch != "" && s.Upstream == "" && s.Verdict != clonestate.OrphanWorktree
		if s.Ahead > 0 {
			c.Ahead++
		}
		if row.NoUpstream {
			c.NoUpstream++
		}
		if row.Credential {
			c.Credentials++
		}
		if row.Level() != model.LevelGreen {
			rows = append(rows, row)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if li, lj := rows[i].Level(), rows[j].Level(); li != lj {
			return li > lj // red before amber
		}
		return rows[i].Path < rows[j].Path
	})
	if len(rows) > model.MaxCloneRows {
		c.Hidden = len(rows) - model.MaxCloneRows
		rows = rows[:model.MaxCloneRows]
	}
	c.Rows = rows
	return c
}

// rel is path relative to the root, as shown. clonestate reports paths below the
// root with its symbolic links resolved, so the root is resolved the same way.
func (e *Engine) rel(path string) string {
	root := e.Root
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	if r, err := filepath.Rel(root, path); err == nil && r != "." && !strings.HasPrefix(r, "..") {
		return r
	}
	return filepath.Base(path)
}

// partialReason says what the scan could not see.
func partialReason(c *model.Clones, err error) string {
	switch {
	case err != nil:
		return "the scan was interrupted: " + shortErr(err)
	case c.Capped:
		return "the repository cap was reached"
	}
	return "some repositories could not be read"
}

// shortErr is err's text, one line.
func shortErr(err error) string {
	first, _, _ := strings.Cut(err.Error(), "\n")
	return first
}

// Runner keeps the latest view of an Engine.
type Runner struct {
	Eng *Engine
	// Every is the time between two passes; 0 means RefreshEvery.
	Every time.Duration

	mu   sync.Mutex
	last *model.Clones
}

// Step scans now.
func (r *Runner) Step(ctx context.Context) {
	v := r.Eng.View(ctx)
	r.mu.Lock()
	r.last = v
	r.mu.Unlock()
}

// Run steps now and then every RefreshEvery until ctx ends. A pass never overlaps
// the next: the ticker drops a tick that finds the previous pass still running.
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
func (r *Runner) Latest() *model.Clones {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last
}

// Source adds the latest clones view to the snapshots of an inner source.
type Source struct {
	Inner interface{ Snapshot() model.Snapshot }
	Run   *Runner
}

// Snapshot is the inner snapshot with the Clones view attached.
func (s Source) Snapshot() model.Snapshot {
	snap := s.Inner.Snapshot()
	snap.Clones = s.Run.Latest()
	return snap
}
