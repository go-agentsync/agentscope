package model

// Clones is the Diagnostics tab's clones view: the git clones and linked worktrees
// under one root, from go-gitsafe/gitsafe's clonestate (local facts only: it never
// fetches, so "behind" is as of each clone's last fetch). Before the first pass
// ended the view is nil, never "every clone is fine"; a root that could not be
// scanned is NotMeasured with the reason; a scan that could not see everything
// (a repository past its timeout, the repository cap reached) is Partial, which is
// never better than amber.
type Clones struct {
	At   int64  `json:"at"` // Unix seconds the pass ended
	Cell Cell   `json:"cell"`
	Root string `json:"root"` // as the user writes it (~/Documents/VCS/GIT/localhost)

	// Counts: each clone or worktree counts once, by clonestate's verdict.
	Total    int `json:"total"`
	Current  int `json:"current"`
	Behind   int `json:"behind"`
	Dirty    int `json:"dirty"`
	Orphan   int `json:"orphan"`
	Stale    int `json:"stale"`
	Unknown  int `json:"unknown"`
	Worktree int `json:"worktrees"` // of Total, the linked worktrees

	// Ahead counts the clones holding commits their upstream does not have;
	// NoUpstream those whose branch tracks nothing; Credentials those whose remote
	// URL carried a credential.
	Ahead       int `json:"ahead"`
	NoUpstream  int `json:"noUpstream"`
	Credentials int `json:"credentials"`

	// What the scan could not see: never folded into a verdict.
	TimedOut int  `json:"timedOut"`
	Escaped  int  `json:"escaped"`
	Failed   int  `json:"failed"`
	Capped   bool `json:"capped"`

	// ElapsedMs is how long the pass took.
	ElapsedMs int64 `json:"elapsedMs"`

	// Rows are the clones that are not green, worst first, at most MaxCloneRows;
	// Hidden counts the ones left out.
	Rows   []CloneRow `json:"rows,omitempty"`
	Hidden int        `json:"hidden,omitempty"`
}

// CloneKindWorktree is the Kind of a linked worktree (a clone's is "clone").
const CloneKindWorktree = "worktree"

// MaxCloneRows bounds the rows of the table.
const MaxCloneRows = 200

// Verdicts of clonestate.
const (
	CloneCurrent = "current"
	CloneBehind  = "behind"
	CloneDirty   = "dirty"
	CloneOrphan  = "orphan-worktree"
	CloneStale   = "stale"
	CloneUnknown = "unknown"
)

// CloneRow is one clone or worktree that is not fully green.
type CloneRow struct {
	Path       string `json:"path"` // relative to the root
	Kind       string `json:"kind"` // "clone" or "worktree"
	Branch     string `json:"branch,omitempty"`
	Verdict    string `json:"verdict"` // a Clone* verdict
	Ahead      int    `json:"ahead,omitempty"`
	Behind     int    `json:"behind,omitempty"`
	Dirty      int    `json:"dirty,omitempty"`
	Untracked  int    `json:"untracked,omitempty"`
	NoUpstream bool   `json:"noUpstream,omitempty"`
	Credential bool   `json:"credential,omitempty"`
	Why        string `json:"why,omitempty"`
}

// Level is the row's colour. Red: a worktree whose main repository is gone
// (orphan), a remote URL carrying a credential, or commits that exist only here
// (ahead of the upstream: lost with the directory). Amber: any other verdict than
// current (dirty, behind, stale, unknown) or a branch tracking nothing. Green
// otherwise.
func (r CloneRow) Level() Level {
	switch {
	case r.Verdict == CloneOrphan || r.Credential || r.Ahead > 0:
		return LevelRed
	case r.Verdict != CloneCurrent || r.NoUpstream:
		return LevelAmber
	}
	return LevelGreen
}

// Level is the view's colour by the one rule of the tab: grey when nothing was
// measured, red when a clone is red, amber when one is amber or the scan was
// partial, green otherwise.
func (c *Clones) Level() Level {
	if c == nil {
		return LevelGrey
	}
	cell := c.Cell
	switch {
	case c.Orphan > 0 || c.Credentials > 0 || c.Ahead > 0:
		cell.Alarm = LevelRed
	case c.Total-c.Current > 0 || c.NoUpstream > 0:
		cell.Alarm = LevelAmber
	}
	return cell.Level()
}

// Unread is the number of repositories the scan could not judge.
func (c *Clones) Unread() int { return c.TimedOut + c.Escaped + c.Failed }
