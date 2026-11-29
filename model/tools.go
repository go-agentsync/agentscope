package model

// Tools is the Diagnostics tab's tools view: the state of the Go programs installed
// in a bin directory, from go-fleettools/staletools (the toolchain and the release
// each was built from, and whether sum.golang.org confirms the module it was built
// from). Before the first pass ended the view is nil, never "no tool is wrong"; a
// directory that could not be read is NotMeasured with the reason.
type Tools struct {
	At   int64  `json:"at"` // Unix seconds the pass ended
	Cell Cell   `json:"cell"`
	Dir  string `json:"dir"` // the directory, as the user writes it (~/.local/bin)
	// Want is the toolchain the others are compared with (the one agentscope runs).
	Want string `json:"want"`
	// The checksum database's verdicts, one count per verdict; a tool counts once.
	Verified   int `json:"verified"`
	Mismatch   int `json:"mismatch"`
	Unverified int `json:"unverified"`
	NoSum      int `json:"nosum"`
	NotGo      int `json:"notgo"`
	// ToolchainBehind counts the tools that parse Go source and were built by an
	// older toolchain than Want: they misreport rather than fail.
	ToolchainBehind int `json:"toolchainBehind"`
	// ReleaseBehind counts the tools whose release is older than the proxy's latest;
	// ReleaseUnread counts those whose proxy could not be asked.
	ReleaseBehind int `json:"releaseBehind"`
	ReleaseUnread int `json:"releaseUnread"`
	// Rows are the tools that are not fully green, worst first.
	Rows []ToolRow `json:"rows,omitempty"`
}

// Verdicts of the checksum database, as sumverify names them.
const (
	SumVerified   = "VERIFIED"
	SumMismatch   = "MISMATCH"
	SumUnverified = "UNVERIFIED"
	SumNoSum      = "NOSUM"
	SumNotGo      = "NOTGO"
)

// Release states, as staletools names them.
const (
	RelCurrent      = "current"
	RelBehind       = "behind"
	RelUnreleased   = "unreleased"
	RelBuiltLocally = "built locally"
	RelNotMeasured  = "not measured"
)

// ToolRow is one installed tool that is not fully green.
type ToolRow struct {
	Name string `json:"name"`
	Sum  string `json:"sum"` // a Sum* verdict
	// Why is one line from the checksum verification ("1 module(s) not confirmed...").
	Why         string `json:"why,omitempty"`
	GoVersion   string `json:"goVersion"`
	ReadsSource bool   `json:"readsSource,omitempty"`
	// ToolchainBehind: it parses Go source and its toolchain is older than Want.
	ToolchainBehind bool   `json:"toolchainBehind,omitempty"`
	Release         string `json:"release"` // a Rel* state
	Installed       string `json:"installed,omitempty"`
	Latest          string `json:"latest,omitempty"`
	Behind          int    `json:"behind,omitempty"` // releases back, for RelBehind
}

// Level is the row's colour: red when the checksum database holds another hash
// (MISMATCH) or could not confirm the tool (UNVERIFIED); amber for a tool built
// from a working tree (NOSUM), a source-reading tool built by an older toolchain,
// or a tool behind its latest release; green otherwise.
func (r ToolRow) Level() Level {
	switch {
	case r.Sum == SumMismatch || r.Sum == SumUnverified:
		return LevelRed
	case r.Sum == SumNoSum || r.ToolchainBehind || r.Release == RelBehind:
		return LevelAmber
	}
	return LevelGreen
}

// Level is the view's colour by the one rule of the tab: grey when nothing was
// measured, red on any MISMATCH or UNVERIFIED, amber on any NOSUM or other amber
// row, green otherwise.
func (t *Tools) Level() Level {
	if t == nil {
		return LevelGrey
	}
	c := t.Cell
	switch {
	case t.Mismatch > 0 || t.Unverified > 0:
		c.Alarm = LevelRed
	case t.NoSum > 0 || t.ToolchainBehind > 0 || t.ReleaseBehind > 0:
		c.Alarm = LevelAmber
	}
	return c.Level()
}

// Total is the number of tools judged.
func (t *Tools) Total() int {
	return t.Verified + t.Mismatch + t.Unverified + t.NoSum + t.NotGo
}
