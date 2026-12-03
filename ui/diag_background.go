package ui

import (
	"strings"
	"time"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-widgets/toolkit"
)

// The background-tasks pane of the Diagnostics tab: the shells and sub-agents each
// session launched, read from the transcripts. Only finished, failed and stopped
// are stated by Claude Code (a notification); running, unknown and orphaned are
// INFERRED from the task's output file and the session registry, and the pane says
// so. Before the first pass ended it is "not measured", never "none". Red: a task
// whose last word is a quota failure nothing resumed, a shell running for over four
// hours, a task an idle session has left for over an hour, a parked agent whose
// notifications wake its parent in a storm. Amber: unknown, orphaned or failed.

// The columns of the background-tasks table.
const (
	BgColTask = iota
	BgColState
	BgColKind
	BgColSession
	BgColStarted
	BgColLast
	BgColWhy
)

// BgTitles are the background table's column titles.
func BgTitles() []string {
	return []string{T("bgcol.task"), T("bgcol.state"), T("bgcol.kind"), T("bgcol.session"), T("bgcol.started"), T("bgcol.last"), T("bgcol.why")}
}

// BgLine is one row of the background table.
type BgLine struct {
	Task, State, Kind, Session, Started, Last, Why string
	Level                                          model.Level
}

// Cells are the row as the table shows it.
func (r BgLine) Cells() []string {
	return []string{r.Task, r.State, r.Kind, r.Session, r.Started, r.Last, r.Why}
}

// bgLine builds a row at now.
func bgLine(r model.BgRow, now time.Time) BgLine {
	l := BgLine{
		Task:    model.Truncate(r.Title, 60),
		State:   T("bg.s." + r.State),
		Kind:    T("bg.k." + r.Kind),
		Session: model.ShortID(r.Session),
		Started: ago(now, time.Unix(r.Start, 0)),
		Last:    ago(now, time.Unix(r.Last, 0)),
		Level:   r.Level(),
	}
	if l.Task == "" {
		l.Task = r.ID
	}
	var why []string
	if r.Why != "" {
		why = append(why, T("bg.w."+r.Why))
	}
	if r.Waits != "" {
		why = append(why, Tf("bg.waits", r.Waits))
	}
	if r.Detail != "" {
		why = append(why, r.Detail)
	}
	if r.Output != "" {
		why = append(why, r.Output)
	}
	l.Why = model.Truncate(strings.Join(why, " · "), 160)
	return l
}

// bgNote is the line under the pane: what was not measured and why, then the
// counts and the notice that the states are inferred.
func bgNote(b *model.Background) string {
	switch {
	case b == nil:
		return T("bg.reading")
	case b.Cell.State == model.NotMeasured:
		return Tf("diag.notmeasuredwhy", b.Cell.Reason)
	}
	note := Tf("bg.counts", model.BgWindowSec/3600, b.Running, b.Waiting, b.Unknown, b.Orphaned, b.Failed, b.Finished, b.Stopped, b.Sessions)
	if b.Hidden > 0 {
		note += "; " + Tf("bg.hidden", b.Hidden)
	}
	if b.Cell.State == model.Partial {
		note += "; " + Tf("bg.partial", b.Cell.Reason)
	}
	return note + ". " + T("bg.rule")
}

// onBackground rebuilds the background rows and the note from the data.
func (d *DiagState) onBackground() {
	b := d.Background.Get()
	var rows []BgLine
	if b != nil {
		now := time.Unix(b.At, 0)
		for _, r := range b.Rows {
			rows = append(rows, bgLine(r, now))
		}
	}
	setList(d.BgRows, rows)
	d.BgNote.Set(bgNote(b))
}

func diagBgColumns(scale float64) []toolkit.TableColumn {
	w := func(v int) int { return int(float64(v)*scale + 0.5) }
	return tableCols(BgTitles(), []int{w(260), w(90), w(60), w(80), w(80), w(80), 0})
}
