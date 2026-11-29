package budget

import (
	"context"
	"sync"
	"time"

	"github.com/go-agentsync/agentscope/model"
)

// RefreshEvery is how often Run rebuilds the view. Reading the ledger is a local
// file read; the /rate_limit call it may trigger is bounded by MinInterval.
const RefreshEvery = 10 * time.Second

// Runner keeps the latest view of an Engine.
type Runner struct {
	Eng *Engine

	mu   sync.Mutex
	last *model.Budget
}

// Step rebuilds the view now.
func (r *Runner) Step(ctx context.Context) {
	v := r.Eng.View(ctx)
	r.mu.Lock()
	r.last = v
	r.mu.Unlock()
}

// Run steps now and then every RefreshEvery until ctx ends.
func (r *Runner) Run(ctx context.Context) {
	r.Step(ctx)
	t := time.NewTicker(RefreshEvery)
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
func (r *Runner) Latest() *model.Budget {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last
}

// Source adds the latest budget view to the snapshots of an inner source.
type Source struct {
	Inner interface{ Snapshot() model.Snapshot }
	Run   *Runner
}

// Snapshot is the inner snapshot with the Budget view attached.
func (s Source) Snapshot() model.Snapshot {
	snap := s.Inner.Snapshot()
	snap.Budget = s.Run.Latest()
	return snap
}
