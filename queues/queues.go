// Package queues builds the lease queue view: who waits in line for which
// resource, behind whom. It only reads agentsync's lock directory
// (<claude dir>/agentsync/locks) through agentsync's own reader, lease.ReadLines,
// which says what it could not read; it never writes a queue or a lease and never
// calls claim or release.
package queues

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-agentsync/agentsync/lease"
)

// DefaultIdle is agentsync's default idle limit: how long a holder may do nothing
// with its lease before another session may take it.
const DefaultIdle = 15 * time.Minute

// Config is where the engine reads.
type Config struct {
	ClaudeDir string        // ~/.claude
	Idle      time.Duration // zero takes DefaultIdle
	Now       func() time.Time
}

// Dir is the lock directory under a Claude directory.
func Dir(claudeDir string) string { return filepath.Join(claudeDir, "agentsync", "locks") }

// Build reads the queues now.
func Build(cfg Config) *model.Queues {
	now := time.Now
	if cfg.Now != nil {
		now = cfg.Now
	}
	idle := cfg.Idle
	if idle <= 0 {
		idle = DefaultIdle
	}
	at := now()
	st := lease.Store{Dir: Dir(cfg.ClaudeDir), Now: func() time.Time { return at }, Idle: idle}
	q := &model.Queues{At: at.Unix(), Cell: model.Cell{State: model.Measured}}

	lines, unread, err := st.ReadLines()
	switch {
	case errors.Is(err, fs.ErrNotExist):
		q.NeverCreated = true
		return q
	case err != nil:
		q.Cell = model.Cell{State: model.NotMeasured, Reason: "cannot list the queue directory: " + cause(err)}
		return q
	}
	var why []string
	if unread > 0 {
		q.Unread = unread
		why = append(why, fmt.Sprintf("%d queue file(s) unreadable", unread))
	}
	leasesKnown := true
	for res, ws := range lines {
		row := model.QueueRow{Resource: res, HolderKnown: true}
		cover, cerr := st.Covering(res)
		if cerr != nil {
			row.HolderKnown, leasesKnown = false, false
		}
		for _, l := range cover {
			if l.Expired(at) {
				continue
			}
			row.Holder, row.Expires, row.Idle = l.Owner, l.Expires.Unix(), l.Idle(at, idle)
			break
		}
		sort.SliceStable(ws, func(i, j int) bool { return ws[i].Since.Before(ws[j].Since) })
		for i, w := range ws {
			row.Waiters = append(row.Waiters, model.QueueWaiter{Session: w.Owner, Since: w.Since.Unix(), Position: i + 1})
		}
		q.Rows = append(q.Rows, row)
	}
	if !leasesKnown {
		why = append(why, "leases unreadable: holders unknown")
	}
	sort.Slice(q.Rows, func(i, j int) bool { return q.Rows[i].Resource < q.Rows[j].Resource })
	if len(why) > 0 {
		q.Cell = model.Cell{State: model.Partial, Reason: strings.Join(why, "; ")}
	}
	return q
}

// cause is err without the path it names: the reason is shown on screen.
func cause(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// Source adds the queue view to the snapshots of an inner source. Reading is a
// few small local files, so it is done at each snapshot.
type Source struct {
	Inner interface{ Snapshot() model.Snapshot }
	Cfg   Config
}

// Snapshot is the inner snapshot with the Queues view attached.
func (s Source) Snapshot() model.Snapshot {
	snap := s.Inner.Snapshot()
	snap.Queues = Build(s.Cfg)
	return snap
}
