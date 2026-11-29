package ui

import (
	"strconv"
	"time"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-widgets/toolkit"
)

// The refusals pane of the Diagnostics tab: one row per session and gate refused
// in the last two hours, read from the transcripts. Before the first pass ended it
// is "not measured", never "none"; a burst or a stuck session is red; the count of
// the replystamp gate is cross-checked against its denial log and a disagreement is
// said, never averaged.

// The columns of the refusals table.
const (
	RColSession = iota
	RColGate
	RColCount
	RColLast
	RColWhy
)

// RefusalTitles are the refusals table's column titles.
func RefusalTitles() []string {
	return []string{T("rcol.session"), T("rcol.gate"), T("rcol.count"), T("rcol.last"), T("rcol.why")}
}

// RefusalLine is one row of the refusals table.
type RefusalLine struct {
	Session, Gate, Count, Last, Why string
	Level                           model.Level
}

// Cells are the row as the table shows it.
func (r RefusalLine) Cells() []string {
	return []string{r.Session, r.Gate, r.Count, r.Last, r.Why}
}

// refusalLine builds a row at now.
func refusalLine(r model.RefusalRow, now time.Time) RefusalLine {
	l := RefusalLine{
		Session: model.ShortID(r.Session),
		Gate:    model.Truncate(r.Gate, 24),
		Count:   strconv.Itoa(r.Count),
		Last:    ago(now, time.Unix(r.Last, 0)),
		Why:     "-",
		Level:   r.Level(),
	}
	switch r.Why {
	case model.RefusalBurst:
		l.Why = T("r.burst")
	case model.RefusalStuck:
		l.Why = T("r.stuck")
	}
	return l
}

// refusalNote is the line under the pane: what was not measured, and why, or a
// disagreement between the transcripts and the denial log.
func refusalNote(r *model.Refusals) string {
	var note string
	switch {
	case r == nil:
		return T("r.reading")
	case r.Cell.State == model.NotMeasured:
		return Tf("diag.notmeasuredwhy", r.Cell.Reason)
	case r.Cell.State == model.Partial:
		note = Tf("diag.partialwhy", r.Cell.Reason)
	case len(r.Rows) == 0:
		note = T("r.empty")
	default:
		note = T("r.ok")
	}
	if r.Check.Disagree() {
		note += "; " + Tf("r.check", r.Check.Transcript, r.Check.Log)
	}
	return note
}

// refusalDetail is the selected row's lines: the gates' latest words to the session.
func refusalDetail(r *model.Refusals, sel int) []string {
	if r == nil || sel < 0 || sel >= len(r.Rows) {
		return []string{T("r.sel")}
	}
	row := r.Rows[sel]
	out := []string{Tf("rd.title", model.ShortID(row.Session))}
	if len(row.Excerpts) == 0 {
		return append(out, T("r.noexcerpt"))
	}
	for _, e := range row.Excerpts {
		out = append(out, Tf("r.detail", clock(e.At), model.Truncate(e.Gate, 24), e.Text))
	}
	return capLines(out)
}

// onRefusals rebuilds the refusals rows, the note and the detail from the data.
func (d *DiagState) onRefusals() {
	r := d.Refusals.Get()
	var rows []RefusalLine
	if r != nil {
		now := time.Unix(r.At, 0)
		for _, row := range r.Rows {
			rows = append(rows, refusalLine(row, now))
		}
	}
	setList(d.RefusalRows, rows)
	d.RefusalNote.Set(refusalNote(r))
	d.onRefSel()
}

// onRefSel rebuilds the detail lines for the selected row.
func (d *DiagState) onRefSel() {
	setList(d.RefDetail, refusalDetail(d.Refusals.Get(), d.RefSel.Get()))
}

func diagRefusalColumns(scale float64) []toolkit.TableColumn {
	w := func(v int) int { return int(float64(v)*scale + 0.5) }
	return tableCols(RefusalTitles(), []int{w(100), 0, w(70), w(90), w(80)})
}
