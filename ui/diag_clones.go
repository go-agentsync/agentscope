package ui

import (
	"github.com/go-agentsync/agentscope/model"
	"github.com/go-widgets/toolkit"
)

// The clones pane of the Diagnostics tab: the git clones and worktrees under the
// workspace root that are not fully green. Before the first pass ended it is "not
// measured", never "none". Red: a worktree whose main clone is gone, a remote URL
// carrying a credential, commits that exist only in this directory. Amber: dirty,
// behind (as of the last fetch: nothing is fetched), stale, unknown, or a branch
// tracking nothing. A scan that could not see everything says so and is never green.

// The columns of the clones table.
const (
	CColClone = iota
	CColState
	CColBranch
	CColSync
	CColChanges
	CColWhy
)

// CloneTitles are the clones table's column titles.
func CloneTitles() []string {
	return []string{T("ccol.clone"), T("ccol.state"), T("ccol.branch"), T("ccol.sync"), T("ccol.changes"), T("ccol.why")}
}

// CloneLine is one row of the clones table.
type CloneLine struct {
	Clone, State, Branch, Sync, Changes, Why string
	Level                                    model.Level
}

// Cells are the row as the table shows it.
func (r CloneLine) Cells() []string {
	return []string{r.Clone, r.State, r.Branch, r.Sync, r.Changes, r.Why}
}

// cloneLine builds a row.
func cloneLine(r model.CloneRow) CloneLine {
	l := CloneLine{
		Clone:  model.Truncate(r.Path, 48),
		State:  r.Verdict,
		Branch: model.Truncate(r.Branch, 28),
		Why:    model.Truncate(r.Why, 120),
		Level:  r.Level(),
	}
	if r.Kind == model.CloneKindWorktree {
		l.State += " (" + T("c.worktree") + ")"
	}
	switch {
	case r.Ahead > 0 && r.Behind > 0:
		l.Sync = Tf("c.aheadbehind", r.Ahead, r.Behind)
	case r.Ahead > 0:
		l.Sync = Tf("c.ahead", r.Ahead)
	case r.Behind > 0:
		l.Sync = Tf("c.behind", r.Behind)
	case r.NoUpstream:
		l.Sync = T("c.noupstream")
	}
	if r.Dirty+r.Untracked > 0 {
		l.Changes = Tf("c.changes", r.Dirty, r.Untracked)
	}
	if r.Credential {
		l.Why = T("c.credential") + "; " + l.Why
	}
	return l
}

// cloneNote is the line under the pane: what was not measured and why, then the
// counts, so that an amber or red count is never hidden by the rows.
func cloneNote(c *model.Clones) string {
	switch {
	case c == nil:
		return T("c.reading")
	case c.Cell.State == model.NotMeasured:
		return Tf("diag.notmeasuredwhy", c.Cell.Reason)
	}
	note := Tf("c.counts", c.Root, c.Total, c.Current, c.Dirty, c.Behind, c.Stale, c.Unknown, c.Orphan)
	note += "; " + Tf("c.signals", c.Ahead, c.NoUpstream, c.Credentials)
	if c.Hidden > 0 {
		note += "; " + Tf("c.hidden", c.Hidden)
	}
	if c.Cell.State == model.Partial {
		note += "; " + Tf("c.partial", c.Unread(), c.Cell.Reason)
	}
	return note + ". " + T("c.rule")
}

// onClones rebuilds the clones rows and the note from the data.
func (d *DiagState) onClones() {
	c := d.Clones.Get()
	var rows []CloneLine
	if c != nil {
		for _, r := range c.Rows {
			rows = append(rows, cloneLine(r))
		}
	}
	setList(d.CloneRows, rows)
	d.CloneNote.Set(cloneNote(c))
}

func diagCloneColumns(scale float64) []toolkit.TableColumn {
	w := func(v int) int { return int(float64(v)*scale + 0.5) }
	return tableCols(CloneTitles(), []int{w(230), w(120), w(120), w(90), w(130), 0})
}
