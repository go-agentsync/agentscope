package model

// Refusals is the Diagnostics tab's refusals view: which session was refused by
// which gate in the last RefusalWindowSec seconds, from the transcripts. Before the
// first pass over the transcripts ended it is NotMeasured, never 0. The count of the
// `replystamp` gate is cross-checked against that program's own denial log; a
// disagreement is shown (Check), never averaged.
type Refusals struct {
	At    int64        `json:"at"` // Unix seconds the view was built
	Cell  Cell         `json:"cell"`
	Rows  []RefusalRow `json:"rows,omitempty"`
	Check RefusalCheck `json:"check"`
}

// RefusalWindowSec is how far back the view looks: two hours.
const RefusalWindowSec = 2 * 3600

// The reasons a row is red.
const (
	// RefusalBurst: the same session was refused by the same gate three times within
	// fifteen minutes.
	RefusalBurst = "burst"
	// RefusalStuck: the session's last three tool results were all refusals and it
	// was refused within the last fifteen minutes.
	RefusalStuck = "stuck"
)

// RefusalRow is one session refused by one gate.
type RefusalRow struct {
	Session string `json:"session"`
	Gate    string `json:"gate"`
	Count   int    `json:"count"`
	Last    int64  `json:"last"` // Unix seconds of the latest refusal
	// Why is RefusalBurst or RefusalStuck when the row is red, "" otherwise.
	Why string `json:"why,omitempty"`
	// Excerpts are the session's latest refusals, newest first, whatever the gate.
	Excerpts []RefusalExcerpt `json:"excerpts,omitempty"`
}

// RefusalExcerpt is the gate's own words of one refusal, already redacted.
type RefusalExcerpt struct {
	At   int64  `json:"at"`
	Gate string `json:"gate"`
	Text string `json:"text"`
}

// Log states of the replystamp cross-check.
const (
	LogOK         = "ok"
	LogAbsent     = "absent"     // no denial log: replystamp denied nothing, or never ran
	LogUnreadable = "unreadable" // the file exists and could not be read
	LogCorrupt    = "corrupt"    // lines that are not records
)

// RefusalCheck compares what the transcripts say replystamp refused with what its
// denial log says.
type RefusalCheck struct {
	Transcript int    `json:"transcript"` // replystamp refusals in the transcripts, in the window
	Log        int    `json:"log"`        // denials in the log, in the window
	State      string `json:"state"`
	Reason     string `json:"reason,omitempty"`
}

// Disagree is true when both counts were read and differ.
func (c RefusalCheck) Disagree() bool {
	return (c.State == LogOK || c.State == LogAbsent) && c.Transcript != c.Log
}

// Level is the row's colour: red when it is a burst or a stuck session, green
// otherwise.
func (r RefusalRow) Level() Level {
	c := Cell{State: Measured}
	if r.Why != "" {
		c.Alarm = LevelRed
	}
	return c.Level()
}
