package model

// Queues is the lease queue view: who waits in line for which resource, behind
// whom. A queue directory that was never created is "none yet" (Measured, no
// rows); one that could not be read is NotMeasured with the reason, never "no one
// waits". Queue files that exist but could not be read are counted in Unread and
// make the view Partial.
type Queues struct {
	At   int64      `json:"at"` // Unix seconds the view was built
	Cell Cell       `json:"cell"`
	Rows []QueueRow `json:"rows,omitempty"`
	// NeverCreated is true when agentsync's lock directory does not exist yet: no
	// session ever claimed anything, which is "none yet", not a failure.
	NeverCreated bool `json:"neverCreated,omitempty"`
	// Unread counts queue files that could not be read; shown whenever above 0.
	Unread int `json:"unread,omitempty"`
}

// QueueRow is one resource with a line.
type QueueRow struct {
	Resource string `json:"resource"`
	// Holder is the owner of the lease covering the resource, "" when none.
	Holder string `json:"holder,omitempty"`
	// HolderKnown is false when the leases could not be read: the holder is then
	// unknown, not absent.
	HolderKnown bool  `json:"holderKnown,omitempty"`
	Expires     int64 `json:"expires,omitempty"` // Unix seconds, 0 without a holder
	// Idle is true when the holder has done nothing with its lease for the idle
	// limit.
	Idle    bool          `json:"idle,omitempty"`
	Waiters []QueueWaiter `json:"waiters"`
}

// QueueWaiter is one session in a line, oldest first.
type QueueWaiter struct {
	Session  string `json:"session"`
	Since    int64  `json:"since"` // Unix seconds
	Position int    `json:"position"`
}

// Level is the row's colour: red when the holder is idle while someone waits, green
// otherwise. A row whose holder is unknown has not been fully measured: amber.
func (r QueueRow) Level() Level {
	c := Cell{State: Measured}
	switch {
	case !r.HolderKnown:
		c.State = Partial
	case r.Idle && len(r.Waiters) > 0:
		c.Alarm = LevelRed
	}
	return c.Level()
}
