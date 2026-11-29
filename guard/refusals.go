package guard

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/go-agentsync/agentscope/model"
)

// The thresholds of the refusals view.
const (
	// BurstN refusals of one gate to one session within BurstWithin is a burst: the
	// session is retrying what the gate will keep refusing.
	BurstN      = 3
	BurstWithin = 15 * time.Minute
	// KeepExcerpts is how many of a session's latest refusals are kept to show.
	KeepExcerpts = 5
	// maxDenyLog bounds what is read of replystamp's denial log (it rotates at 1 MiB).
	maxDenyLog = 8 << 20
)

// Event is one refusal read from a transcript: a gate's refusal of a tool call, or
// a Stop hook's blocking error.
type Event struct {
	T       int64  `json:"t"` // Unix seconds
	Session string `json:"s"`
	Gate    string `json:"g"`
	Text    string `json:"x,omitempty"` // the gate's words, redacted and capped (see Excerpt)
}

// Streak is how many tool results at the end of a session's transcript were
// refusals in a row, and when the latest was.
type Streak struct {
	Session string
	N       int
	Last    int64
}

// RefusalInput is what the refusals view is built from.
type RefusalInput struct {
	Now        time.Time
	Events     []Event
	Streaks    []Streak
	Scanned    bool // a pass over the transcripts ended
	Unreadable int  // transcripts that could not be opened
	// LogPath is replystamp's denial log; LogErr says why there is none to name.
	LogPath, LogErr string
}

// DenyLogPath is where replystamp keeps its denial log: its state directory under
// the user's config directory.
func DenyLogPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "fleettools", "replystamp", "denials.jsonl"), nil
}

// BuildRefusals builds the view: session by gate counts over the window, the
// latest refusals of each session, and the cross-check with replystamp's log.
func BuildRefusals(in RefusalInput) *model.Refusals {
	r := &model.Refusals{At: in.Now.Unix()}
	if !in.Scanned {
		r.Cell = model.Cell{State: model.NotMeasured, Reason: "the first pass over the transcripts has not ended"}
		return r
	}
	cut := in.Now.Add(-model.RefusalWindowSec * time.Second).Unix()
	type key struct{ session, gate string }
	times := map[key][]int64{}
	bySession := map[string][]Event{}
	for _, e := range in.Events {
		if e.T < cut || e.T > in.Now.Unix() {
			continue
		}
		k := key{e.Session, e.Gate}
		times[k] = append(times[k], e.T)
		bySession[e.Session] = append(bySession[e.Session], e)
	}
	excerpts := map[string][]model.RefusalExcerpt{}
	stuckGate := map[string]string{}
	stuck := map[string]bool{}
	for _, s := range in.Streaks {
		if s.N >= BurstN && in.Now.Sub(time.Unix(s.Last, 0)) <= BurstWithin {
			stuck[s.Session] = true
		}
	}
	for ses, es := range bySession {
		sort.SliceStable(es, func(i, j int) bool { return es[i].T > es[j].T }) // newest first
		stuckGate[ses] = es[0].Gate
		for _, e := range es[:min(len(es), KeepExcerpts)] {
			excerpts[ses] = append(excerpts[ses], model.RefusalExcerpt{At: e.T, Gate: e.Gate, Text: e.Text})
		}
	}
	for k, ts := range times {
		sort.Slice(ts, func(i, j int) bool { return ts[i] < ts[j] })
		row := model.RefusalRow{Session: k.session, Gate: k.gate, Count: len(ts), Last: ts[len(ts)-1], Excerpts: excerpts[k.session]}
		for i := BurstN - 1; i < len(ts); i++ {
			if time.Duration(ts[i]-ts[i-BurstN+1])*time.Second <= BurstWithin {
				row.Why = model.RefusalBurst
				break
			}
		}
		if row.Why == "" && stuck[k.session] && stuckGate[k.session] == k.gate {
			row.Why = model.RefusalStuck
		}
		r.Rows = append(r.Rows, row)
	}
	sort.Slice(r.Rows, func(i, j int) bool {
		a, b := r.Rows[i], r.Rows[j]
		switch {
		case (a.Why != "") != (b.Why != ""):
			return a.Why != ""
		case a.Last != b.Last:
			return a.Last > b.Last
		case a.Session != b.Session:
			return a.Session < b.Session
		}
		return a.Gate < b.Gate
	})
	for k, ts := range times {
		if k.gate == Replystamp {
			r.Check.Transcript += len(ts)
		}
	}
	r.Check.Log, r.Check.State, r.Check.Reason = readDenials(in.LogPath, in.LogErr, time.Unix(cut, 0))

	var why []string
	if in.Unreadable > 0 {
		why = append(why, fmt.Sprintf("%d transcript(s) could not be opened", in.Unreadable))
	}
	switch r.Check.State {
	case model.LogUnreadable, model.LogCorrupt:
		why = append(why, "replystamp's denial log: "+r.Check.Reason)
	}
	if r.Check.Disagree() {
		why = append(why, fmt.Sprintf("replystamp: the transcripts say %d refusal(s), its denial log %d", r.Check.Transcript, r.Check.Log))
	}
	r.Cell = model.Cell{State: model.Measured}
	if len(why) > 0 {
		r.Cell = model.Cell{State: model.Partial, Reason: strings.Join(why, "; ")}
	}
	return r
}

// readDenials counts replystamp's denials since a time. A log that is not there is
// "absent" (replystamp denied nothing, or is not installed): zero, and said so. One
// that cannot be read or holds lines that are not records is not a count of zero.
func readDenials(path, pathErr string, since time.Time) (n int, state, reason string) {
	if pathErr != "" {
		return 0, model.LogUnreadable, pathErr
	}
	st, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return 0, model.LogAbsent, ""
	case err != nil:
		return 0, model.LogUnreadable, cause(err)
	case st.Size() > maxDenyLog:
		return 0, model.LogUnreadable, fmt.Sprintf("larger than %d MiB", maxDenyLog>>20)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, model.LogUnreadable, cause(err)
	}
	bad := 0
	for _, line := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var rec struct {
			Time string `json:"time"`
		}
		at, perr := time.Time{}, json.Unmarshal([]byte(line), &rec)
		if perr == nil {
			at, perr = time.Parse(time.RFC3339Nano, rec.Time)
		}
		if perr != nil {
			bad++
			continue
		}
		if !at.Before(since) {
			n++
		}
	}
	if bad > 0 {
		return n, model.LogCorrupt, fmt.Sprintf("%d line(s) are not records", bad)
	}
	return n, model.LogOK, ""
}

// cause is an error without the path it names.
func cause(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}
