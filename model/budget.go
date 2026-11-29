package model

import "time"

// BudgetRedBelow is the share of the limit below which a budget is red.
const BudgetRedBelow = 0.10

// SecondaryWindow is how far back a secondary-limit refusal keeps a token red.
const SecondaryWindow = 15 * time.Minute

// Budget is the REST budget view: how much of GitHub's REST quota is left, until
// when, and who spent it. It reads the call ledger and at most one free
// GET /rate_limit per token per minute; it never carries a token, only its
// fingerprint.
type Budget struct {
	At int64 `json:"at"` // Unix seconds the view was built
	// Cell is the whole view: NotMeasured with the reason when nothing could be
	// read (no token file, /rate_limit unreadable, ledger empty).
	Cell Cell `json:"cell"`
	// Rows are the readings, one per token fingerprint and resource.
	Rows []BudgetRow `json:"rows,omitempty"`
	// Spenders is who spent the last hour, most units first; Unattributed is what
	// the counter moved without a recorded call, valid only when UnattributedKnown.
	Spenders          []BudgetSpender `json:"spenders,omitempty"`
	Unattributed      int             `json:"unattributed,omitempty"`
	UnattributedKnown bool            `json:"unattributedKnown,omitempty"`
	// Torn counts ledger lines that could not be read; shown, never hidden.
	Torn int `json:"torn,omitempty"`
}

// BudgetRow is one token's resource.
type BudgetRow struct {
	Token     string `json:"token"`          // fingerprint, never the token
	File      string `json:"file,omitempty"` // base name of the token file
	Resource  string `json:"resource"`       // core, graphql, ...
	Limit     int    `json:"limit"`
	Remaining int    `json:"remaining"`
	Reset     int64  `json:"reset"`            // Unix seconds the window ends
	Observed  int64  `json:"observed"`         // Unix seconds of the reading
	Source    string `json:"source,omitempty"` // "rate_limit" or "headers"
	// Secondary is the last secondary-limit refusal of this token (Unix seconds),
	// 0 for none in the ledger.
	Secondary int64 `json:"secondary,omitempty"`
}

// BudgetSpender is what one session or program is known to have spent.
type BudgetSpender struct {
	Session string `json:"session,omitempty"` // short id; "" = not a session
	Program string `json:"program,omitempty"`
	Calls   int    `json:"calls"`
	Units   int    `json:"units"`
}

// Level is the row's colour at now: red when under BudgetRedBelow of the limit
// or when a secondary limit answered in the last SecondaryWindow, green
// otherwise. A row without a limit has not been measured.
func (r BudgetRow) Level(now time.Time) Level {
	c := Cell{State: Measured}
	if r.Limit <= 0 || r.Observed == 0 {
		c.State = NotMeasured
	} else if float64(r.Remaining) < BudgetRedBelow*float64(r.Limit) {
		c.Alarm = LevelRed
	}
	if r.Secondary != 0 && now.Sub(time.Unix(r.Secondary, 0)) <= SecondaryWindow {
		c.State, c.Alarm = Measured, LevelRed
	}
	return c.Level()
}
