package model

// Background is the Diagnostics tab's background-tasks view: the shells and
// sub-agents each session launched in the background, what state they are in, how
// long they have run, and which are orphaned or stuck. It is read from the
// transcripts (the launch and the task notifications) and, for liveness, from the
// task output files and the session registry. All three are undocumented Claude
// Code internals, and no process id or exit status is recorded per task: a task
// with no notification is never "finished", its liveness is INFERRED, and the view
// says so. Before the first pass over the transcripts ended it is NotMeasured,
// never "no tasks". Known limit: the window is BgWindowSec, so a shell launched
// longer ago than that, with no notification since, leaves the view.
type Background struct {
	At   int64 `json:"at"` // Unix seconds the view was built
	Cell Cell  `json:"cell"`

	// Counts over the tasks of the window (BgWindowSec), each task once, by state.
	Running  int `json:"running"`
	Waiting  int `json:"waiting"`
	Unknown  int `json:"unknown"`
	Orphaned int `json:"orphaned"`
	Failed   int `json:"failed"`
	Finished int `json:"finished"`
	Stopped  int `json:"stopped"`
	// Sessions is how many sessions have a task that is neither finished, failed
	// nor stopped.
	Sessions int `json:"sessions"`
	// Storms counts the tasks whose notifications woke their parent in a storm.
	Storms int `json:"storms"`
	// NoRegistry is true when the session registry could not be read: no task
	// is then judged orphaned.
	NoRegistry bool `json:"noRegistry,omitempty"`

	// Rows are the tasks worth a look, worst first, at most MaxBgRows; Hidden counts
	// the ones left out.
	Rows   []BgRow `json:"rows,omitempty"`
	Hidden int     `json:"hidden,omitempty"`
}

// The thresholds of the view, in seconds (and counts).
const (
	// BgWindowSec is how far back a task is kept: its launch and notifications.
	BgWindowSec = 48 * 3600
	// BgFreshSec is how recently an output file must have changed to say a task is
	// running.
	BgFreshSec = 30 * 60
	// BgStuckSec is how long an idle session may leave a task without a sign of
	// life before it is red.
	BgStuckSec = 3600
	// BgLongSec is how long a background shell may run before it is red.
	BgLongSec = 4 * 3600
	// BgQuotaSec is how long a task that failed on a quota error stays red when
	// nothing resumed it.
	BgQuotaSec = 24 * 3600
	// BgStormN notifications of one task, each saying it waits on its own
	// background work, within BgStormSec, are a storm: each one woke the parent's
	// whole context.
	BgStormN   = 5
	BgStormSec = 3600
	// BgStormKeepSec is how long a storm stays on screen after its last
	// notification.
	BgStormKeepSec = 6 * 3600
	// MaxBgRows bounds the rows of the table.
	MaxBgRows = 100
)

// Kinds of task.
const (
	BgBash  = "bash"
	BgAgent = "agent"
)

// States of a task. Only Finished, Failed and Stopped are stated by Claude Code
// (a notification); the others are inferred.
const (
	BgRunning  = "running"  // its output changed within BgFreshSec, or it just started
	BgWaiting  = "waiting"  // an agent parked on its own background work
	BgUnknown  = "unknown"  // the session lives, the output is stale: no evidence either way
	BgOrphaned = "orphaned" // its session is gone and no notification came
	BgFinished = "finished"
	BgFailed   = "failed"
	BgStopped  = "stopped"
)

// The reasons a row is red.
const (
	// BgQuota: the task's last word is a failure on a quota limit and nothing
	// resumed it.
	BgQuota = "quota"
	// BgLong: a background shell has run for more than BgLongSec.
	BgLong = "long"
	// BgStuck: the session is alive and idle, and the task's latest sign of
	// life is more than BgStuckSec old: an idle session waiting on a quiet task looks exactly like a dead
	// one, which is the point.
	BgStuck = "stuck"
	// BgStorm: BgStormN notifications of one task within BgStormSec.
	BgStorm = "storm"
)

// BgRow is one task.
type BgRow struct {
	Session string `json:"session"`
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Title   string `json:"title,omitempty"` // the description or command, redacted and capped
	Waits   string `json:"waits,omitempty"` // what a waiting verb of the fleet waits for
	State   string `json:"state"`
	Start   int64  `json:"start"` // Unix seconds of the launch
	Last    int64  `json:"last"`  // Unix seconds of the latest sign of life: output or notification
	Notes   int    `json:"notes"` // notifications of the task in the window
	// Why is a Bg reason when the row is red, "" otherwise.
	Why string `json:"why,omitempty"`
	// Output is the last line of a shell's output, redacted and capped.
	Output string `json:"output,omitempty"`
	// Detail is a failure's own words, redacted and capped.
	Detail string `json:"detail,omitempty"`
}

// Level is the row's colour: red when it has a reason, amber when its state is
// only inferred (unknown, orphaned) or it failed, green otherwise.
func (r BgRow) Level() Level {
	switch {
	case r.Why != "":
		return LevelRed
	case r.State == BgUnknown || r.State == BgOrphaned || r.State == BgFailed:
		return LevelAmber
	}
	return LevelGreen
}

// Level is the view's colour by the one rule of the tab: grey when nothing was
// measured, red when a row is red, amber when one is amber or the pass was partial,
// green otherwise.
func (b *Background) Level() Level {
	if b == nil {
		return LevelGrey
	}
	cell := b.Cell
	for _, r := range b.Rows {
		switch r.Level() {
		case LevelRed:
			cell.Alarm = LevelRed
		case LevelAmber:
			if cell.Alarm != LevelRed {
				cell.Alarm = LevelAmber
			}
		}
	}
	return cell.Level()
}
