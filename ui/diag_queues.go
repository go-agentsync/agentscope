package ui

import (
	"strings"
	"time"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-widgets/toolkit"
)

// The lease queue pane of the Diagnostics tab: one row per resource with a line,
// its holder and the sessions waiting behind it. A directory that could not be
// read is "not measured", never "no one waits"; queue files that could not be
// read are always counted; a holder idle while someone waits is red.

// The columns of the queue table.
const (
	QColResource = iota
	QColHolder
	QColExpires
	QColWaiting
)

// QueueTitles are the queue table's column titles.
func QueueTitles() []string {
	return []string{T("qcol.resource"), T("qcol.holder"), T("qcol.expires"), T("qcol.waiting")}
}

// QueueLine is one row of the queue table.
type QueueLine struct {
	Resource, Holder, Expires, Waiting string
	Level                              model.Level
}

// Cells are the row as the table shows it.
func (r QueueLine) Cells() []string {
	return []string{r.Resource, r.Holder, r.Expires, r.Waiting}
}

// queueLine builds a row at now.
func queueLine(r model.QueueRow, now time.Time) QueueLine {
	l := QueueLine{Resource: model.Truncate(r.Resource, 32), Level: r.Level(), Expires: "-"}
	switch {
	case !r.HolderKnown:
		l.Holder = T("q.unknown")
	case r.Holder == "":
		l.Holder = T("q.free")
	default:
		l.Holder = model.ShortID(r.Holder)
		if r.Idle {
			l.Holder += T("q.idle")
		}
		l.Expires = clock(r.Expires)
	}
	var ws []string
	for _, w := range r.Waiters {
		ws = append(ws, Tf("q.waiter", w.Position, model.ShortID(w.Session), ago(now, time.Unix(w.Since, 0))))
	}
	l.Waiting = model.Truncate(strings.Join(ws, ", "), 120)
	return l
}

// queueNote is the line under the pane: what was not measured, and why.
func queueNote(q *model.Queues) string {
	var note string
	switch {
	case q == nil:
		return T("q.reading")
	case q.Cell.State == model.NotMeasured:
		return Tf("diag.notmeasuredwhy", q.Cell.Reason)
	case q.Cell.State == model.Partial:
		note = Tf("diag.partialwhy", q.Cell.Reason)
	case q.NeverCreated:
		note = T("q.none")
	case len(q.Rows) == 0:
		note = T("q.empty")
	default:
		note = T("q.ok")
	}
	if q.Unread > 0 && q.Cell.State == model.Measured {
		// A producer that counted unread files without saying the view is partial
		// is still heard: the count is never hidden.
		note += "; " + Tf("q.unread", q.Unread)
	}
	return note
}

// onQueues rebuilds the queue rows and the note from the data.
func (d *DiagState) onQueues() {
	q := d.Queues.Get()
	var rows []QueueLine
	if q != nil {
		now := time.Unix(q.At, 0)
		for _, r := range q.Rows {
			rows = append(rows, queueLine(r, now))
		}
	}
	setList(d.QueueRows, rows)
	d.QueueNote.Set(queueNote(q))
}

func diagQueueColumns(scale float64) []toolkit.TableColumn {
	w := func(v int) int { return int(float64(v)*scale + 0.5) }
	return tableCols(QueueTitles(), []int{0, w(130), w(70), w(260)})
}
