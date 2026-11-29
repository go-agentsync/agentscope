package ui

import (
	"github.com/go-agentsync/agentscope/model"
	"github.com/go-widgets/toolkit"
)

// The tools pane of the Diagnostics tab: the Go programs installed in the bin
// directory that are not fully green. Before the first pass ended it is "not
// measured", never "none"; a tool the checksum database holds another hash for, or
// could not confirm, is red; one built from a working tree (no sum), built by an
// older toolchain while it parses Go source, or behind its latest release is amber.

// The columns of the tools table.
const (
	TColTool = iota
	TColSum
	TColToolchain
	TColRelease
	TColWhy
)

// ToolTitles are the tools table's column titles.
func ToolTitles() []string {
	return []string{T("tcol.tool"), T("tcol.sum"), T("tcol.toolchain"), T("tcol.release"), T("tcol.why")}
}

// ToolLine is one row of the tools table.
type ToolLine struct {
	Tool, Sum, Toolchain, Release, Why string
	Level                              model.Level
}

// Cells are the row as the table shows it.
func (r ToolLine) Cells() []string {
	return []string{r.Tool, r.Sum, r.Toolchain, r.Release, r.Why}
}

// toolLine builds a row.
func toolLine(r model.ToolRow) ToolLine {
	l := ToolLine{
		Tool:      model.Truncate(r.Name, 28),
		Sum:       r.Sum,
		Toolchain: r.GoVersion,
		Release:   r.Release,
		Why:       model.Truncate(r.Why, 120),
		Level:     r.Level(),
	}
	if r.ToolchainBehind {
		l.Toolchain += T("t.older")
	}
	if r.Release == model.RelBehind {
		l.Release = Tf("t.behind", r.Behind, r.Installed, r.Latest)
	}
	return l
}

// toolNote is the line under the pane: what was not measured and why, then the
// counts, so that an amber count (no sum) is never hidden by the rows.
func toolNote(t *model.Tools) string {
	switch {
	case t == nil:
		return T("t.reading")
	case t.Cell.State == model.NotMeasured:
		return Tf("diag.notmeasuredwhy", t.Cell.Reason)
	}
	note := Tf("t.counts", t.Dir, t.Total(), t.Verified, t.Mismatch, t.Unverified, t.NoSum)
	if t.ToolchainBehind > 0 {
		note += "; " + Tf("t.tc", t.ToolchainBehind, t.Want)
	}
	if t.ReleaseBehind > 0 {
		note += "; " + Tf("t.rel", t.ReleaseBehind)
	}
	if t.ReleaseUnread > 0 {
		note += "; " + Tf("t.relunread", t.ReleaseUnread)
	}
	return note + ". " + T("t.rule")
}

// onTools rebuilds the tools rows and the note from the data.
func (d *DiagState) onTools() {
	t := d.Tools.Get()
	var rows []ToolLine
	if t != nil {
		for _, r := range t.Rows {
			rows = append(rows, toolLine(r))
		}
	}
	setList(d.ToolRows, rows)
	d.ToolNote.Set(toolNote(t))
}

func diagToolColumns(scale float64) []toolkit.TableColumn {
	w := func(v int) int { return int(float64(v)*scale + 0.5) }
	return tableCols(ToolTitles(), []int{w(150), w(100), w(110), w(190), 0})
}
