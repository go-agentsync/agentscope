package model

// State is how well a value was measured. "Not measured" is never zero: a view
// that could not read its source says so and shows no number.
type State int

const (
	// NotMeasured is a source that could not be read (or has not been yet).
	NotMeasured State = iota
	// Partial is a source read in part: some of it was missing or unreadable.
	Partial
	// Measured is a source read in full.
	Measured
)

// Level is the colour a cell takes.
type Level int

const (
	// LevelGrey is not measured.
	LevelGrey Level = iota
	// LevelGreen is measured and nothing is wrong.
	LevelGreen
	// LevelAmber is something to look at, or a measurement that is only partial.
	LevelAmber
	// LevelRed is something wrong right now.
	LevelRed
)

// Cell is one diagnostic value's measurement state, with the reason when it is
// not whole. Alarm is what the value itself says (LevelAmber or LevelRed), used
// only when the value was measured; the colour rule is Level.
type Cell struct {
	State  State  `json:"state"`
	Reason string `json:"reason,omitempty"`
	Alarm  Level  `json:"alarm,omitempty"`
}

// Level is the one colour rule of every diagnostic pane: grey when nothing was
// measured, never better than amber when the measure is partial, and green only
// when the value was measured in full and raised no alarm.
func (c Cell) Level() Level {
	switch c.State {
	case Measured:
		if c.Alarm == LevelAmber || c.Alarm == LevelRed {
			return c.Alarm
		}
		return LevelGreen
	case Partial:
		if c.Alarm == LevelRed {
			return LevelRed
		}
		return LevelAmber
	}
	return LevelGrey
}
