package bgtask

import (
	"fmt"
	"sort"
	"time"

	"github.com/go-agentsync/agentscope/model"
)

// Output is what is known of a task's output file: when it last changed and its
// last line (already redacted and capped).
type Output struct {
	MTime int64
	Last  string
}

// Session is what the session registry says of a session with a live process.
type Session struct{ Idle bool }

// Input is what the view is built from at Now.
type Input struct {
	Now    time.Time
	Events []Event
	// Scanned is whether a pass over the transcripts has ended; Unreadable how many
	// transcripts the last pass could not open.
	Scanned    bool
	Unreadable int
	// Sessions are the sessions with a live process, from the registry; nil when the
	// registry could not be read, in which case no task is judged orphaned.
	Sessions map[string]Session
	// Stat reads a task's output file; ok is false when there is none (or it was
	// refused). nil reads none.
	Stat func(proj, session, id string) (o Output, ok bool)
}

type task struct {
	session, id, kind, title, waits, proj string
	start, last                           int64
	notes                                 int
	class                                 string
	quota                                 bool
	detail                                string
	waiting                               []int64
}

type key struct{ session, id string }

// Build is the Diagnostics tab's background-tasks view.
func Build(in Input) *model.Background {
	b := &model.Background{At: in.Now.Unix()}
	if !in.Scanned {
		b.Cell = model.Cell{State: model.NotMeasured, Reason: "the first pass over the transcripts has not ended"}
		return b
	}
	now := in.Now.Unix()
	evs := append([]Event(nil), in.Events...)
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].T < evs[j].T })
	tasks := map[key]*task{}
	var order []*task
	for _, e := range evs {
		if e.T < now-model.BgWindowSec || e.ID == "" || e.Session == "" {
			continue
		}
		t := tasks[key{e.Session, e.ID}]
		if t == nil {
			t = &task{session: e.Session, id: e.ID, kind: e.Kind, start: e.T}
			tasks[key{e.Session, e.ID}] = t
			order = append(order, t)
		}
		if e.Proj != "" {
			t.proj = e.Proj
		}
		t.last = max(t.last, e.T)
		switch e.Op {
		case OpLaunch:
			t.start, t.kind = e.T, e.Kind
			t.title, t.waits = e.Title, e.Waits
		case OpNotify:
			t.notes++
			t.class, t.quota, t.detail = e.Class, e.Quota, e.Detail
			if e.Class == ClassWaiting {
				t.waiting = append(t.waiting, e.T)
			}
		}
	}
	var rows []model.BgRow
	live := map[string]bool{}
	for _, t := range order {
		r := judge(t, in, now)
		switch r.State {
		case model.BgRunning:
			b.Running++
		case model.BgWaiting:
			b.Waiting++
		case model.BgUnknown:
			b.Unknown++
		case model.BgOrphaned:
			b.Orphaned++
		case model.BgFailed:
			b.Failed++
		case model.BgFinished:
			b.Finished++
		case model.BgStopped:
			b.Stopped++
		}
		if r.Why == model.BgStorm {
			b.Storms++
		}
		open := r.State != model.BgFinished && r.State != model.BgFailed && r.State != model.BgStopped
		if open {
			live[t.session] = true
		}
		if open || r.Why != "" || (r.State == model.BgFailed && now-t.last <= model.BgQuotaSec) {
			rows = append(rows, r)
		}
	}
	b.Sessions = len(live)
	sort.SliceStable(rows, func(i, j int) bool {
		if li, lj := rows[i].Level(), rows[j].Level(); li != lj {
			return li > lj
		}
		return rows[i].Last > rows[j].Last
	})
	if len(rows) > model.MaxBgRows {
		b.Hidden = len(rows) - model.MaxBgRows
		rows = rows[:model.MaxBgRows]
	}
	b.Rows = rows
	b.Cell = model.Cell{State: model.Measured}
	var why []string
	if in.Unreadable > 0 {
		why = append(why, fmt.Sprintf("%d transcripts could not be read", in.Unreadable))
	}
	if in.Sessions == nil {
		b.NoRegistry = true
		why = append(why, "the session registry could not be read: no task is judged orphaned")
	}
	if len(why) > 0 {
		b.Cell = model.Cell{State: model.Partial, Reason: join(why)}
	}
	return b
}

func join(s []string) string {
	out := s[0]
	for _, x := range s[1:] {
		out += "; " + x
	}
	return out
}

// judge is one task's row: its state from the last notification, else from its
// output file and its session, and the reason it is red, if it is.
func judge(t *task, in Input, now int64) model.BgRow {
	r := model.BgRow{Session: t.session, ID: t.id, Kind: t.kind, Title: t.title, Waits: t.waits,
		Start: t.start, Last: t.last, Notes: t.notes}
	sess, alive := in.Sessions[t.session]
	switch t.class {
	case ClassFinished:
		r.State = model.BgFinished
	case ClassFailed:
		r.State = model.BgFailed
	case ClassStopped:
		r.State = model.BgStopped
	}
	if r.State != "" { // stated by Claude Code
		if r.State == model.BgFailed {
			r.Detail = t.detail
			if t.quota && now-t.last <= model.BgQuotaSec {
				r.Why = model.BgQuota
			}
		}
		return r
	}
	if t.class == ClassWaiting {
		r.State = model.BgWaiting
	} else {
		var o Output
		var ok bool
		if in.Stat != nil {
			o, ok = in.Stat(t.proj, t.session, t.id)
		}
		if ok {
			r.Last = max(r.Last, o.MTime)
			if t.kind == model.BgBash { // an agent's output is its transcript: only its age is read
				r.Output = o.Last
			}
		}
		if (ok && now-o.MTime <= model.BgFreshSec) || (!ok && now-t.start <= model.BgFreshSec) {
			r.State = model.BgRunning
		} else {
			r.State = model.BgUnknown
		}
	}
	if in.Sessions != nil && !alive {
		r.State = model.BgOrphaned
	}
	switch {
	case storm(t.waiting, now):
		r.Why = model.BgStorm
	case t.kind == model.BgBash && r.State == model.BgRunning && now-t.start > model.BgLongSec:
		r.Why = model.BgLong
	case alive && sess.Idle && now-r.Last > model.BgStuckSec:
		r.Why = model.BgStuck
	}
	return r
}

// storm reports whether BgStormN notifications fell within BgStormSec, the last
// of them within BgStormKeepSec of now.
func storm(ts []int64, now int64) bool {
	for i := model.BgStormN - 1; i < len(ts); i++ {
		if ts[i]-ts[i-model.BgStormN+1] <= model.BgStormSec && now-ts[i] <= model.BgStormKeepSec {
			return true
		}
	}
	return false
}
