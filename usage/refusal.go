package usage

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/go-agentsync/agentscope/guard"
	"github.com/go-agentsync/agentscope/model"
)

// refHour is the resolution of the kept refusal counts.
const refHour = 3600

// RefusalWindow is how far back refusals are kept with their words and sessions,
// for the Diagnostics tab; maxEvents bounds how many.
const (
	RefusalWindow = model.RefusalWindowSec * time.Second
	maxEvents     = 2000
)

// refKey is the refusals of one gate in one hour.
type refKey struct {
	Hour int64
	Gate string
}

// cachedRef is a count as kept on disk.
type cachedRef struct {
	H int64  `json:"h"`
	G string `json:"g"`
	N int64  `json:"n"`
}

var (
	resultMark = []byte(`"tool_result"`)
	hookMark   = []byte(`hook error`)
	denyMark   = []byte(`permissionDecision`)
	userMark   = []byte(`"type":"user"`)
	blockMark  = []byte(`"blockingError"`)
)

// resultLine is a transcript entry that can carry a gate's refusal: a tool result.
// Only the shape is decoded; the text is read to tell the gate, never kept.
type resultLine struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Message   struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type resultItem struct {
	Type    string          `json:"type"`
	IsError bool            `json:"is_error"`
	Content json.RawMessage `json:"content"`
}

// resultText is a tool result's text: a string, or the text parts of a list.
func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

// foldRefusals counts the gate refusals of one transcript line, and reports
// whether the line was one (so the caller does not read it as an assistant entry).
// A line that mentions a hook without being a refusal -- a file, a test's output --
// is not counted: the refusal must be what the tool result STARTS with.
func (s *Scanner) foldRefusals(line []byte, fs *fileState) bool {
	if bytes.Contains(line, blockMark) && s.foldBlock(line, fs) {
		return true
	}
	if !bytes.Contains(line, resultMark) {
		return false
	}
	if !(bytes.Contains(line, hookMark) || bytes.Contains(line, denyMark)) {
		if bytes.Contains(line, userMark) {
			fs.Streak = 0 // a tool result that is no refusal ends a run of them
		}
		return false
	}
	var l resultLine
	if json.Unmarshal(line, &l) != nil || l.Type != "user" {
		return false
	}
	at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
	if err != nil {
		return false
	}
	var items []resultItem
	if json.Unmarshal(l.Message.Content, &items) != nil {
		return false
	}
	found := false
	for _, it := range items {
		if it.Type != "tool_result" {
			continue
		}
		body, ok := guard.Refusal(resultText(it.Content), it.IsError)
		if !ok {
			fs.Streak = 0
			continue
		}
		found = true
		fs.Streak++
		fs.LastRef = at.Unix()
		gate := guard.Attribute(body)
		s.addEvent(at, fs.ses, gate, body)
		if at.Before(s.refCut) {
			continue
		}
		hour := at.Unix() - at.Unix()%refHour
		s.refs[refKey{hour, gate}]++
		s.dirty = true
	}
	return found
}

// blockLine is a transcript entry that records a Stop hook's blocking error: an
// attachment naming the hook's command. A line that only mentions a hook is not one:
// the shape is what is read, not the words.
type blockLine struct {
	Type       string `json:"type"`
	Timestamp  string `json:"timestamp"`
	Attachment struct {
		BlockingError struct {
			Text    string `json:"blockingError"`
			Command string `json:"command"`
		} `json:"blockingError"`
	} `json:"attachment"`
}

// foldBlock records a Stop hook's blocking error as a refusal of the gate the
// hook's command names, and reports whether the line was one.
func (s *Scanner) foldBlock(line []byte, fs *fileState) bool {
	var l blockLine
	if json.Unmarshal(line, &l) != nil || l.Type != "attachment" || l.Attachment.BlockingError.Command == "" {
		return false
	}
	at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
	if err != nil {
		return false
	}
	s.addEvent(at, fs.ses, guard.StopGate(l.Attachment.BlockingError.Command), l.Attachment.BlockingError.Text)
	return true
}

// addEvent keeps a refusal of the last RefusalWindow, with the gate's words.
func (s *Scanner) addEvent(at time.Time, session, gate, text string) {
	if at.Before(s.evCut) {
		return
	}
	s.evs = append(s.evs, guard.Event{T: at.Unix(), Session: session, Gate: gate, Text: guard.Excerpt(text, s.home)})
	if len(s.evs) > maxEvents {
		s.evs = s.evs[len(s.evs)-maxEvents:]
	}
	s.dirty = true
}

// sessionOf is the session a transcript belongs to: its file name, or for a
// sub-agent's transcript (kept in <session>/subagents) the session's.
func sessionOf(p string) string {
	dir := filepath.Dir(p)
	if filepath.Base(dir) == "subagents" {
		return filepath.Base(filepath.Dir(dir))
	}
	return strings.TrimSuffix(filepath.Base(p), ".jsonl")
}

// inside reports whether a link resolves to a file under the transcript root.
func (s *Scanner) inside(p string) bool {
	// A name that does not resolve is "": Rel refuses to relate it to the root, which
	// is how every failure here ends -- one verdict, not three.
	root, _ := filepath.EvalSymlinks(s.root)
	target, _ := filepath.EvalSymlinks(p)
	rel, err := filepath.Rel(root, target)
	return root != "" && target != "" && err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Events is the refusals of the last RefusalWindow, oldest first.
func (s *Scanner) Events() []guard.Event {
	out := append([]guard.Event(nil), s.evs...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].T < out[j].T })
	return out
}

// Streaks is, per transcript, the refusals at its end that follow one another.
func (s *Scanner) Streaks() []guard.Streak {
	var out []guard.Streak
	for p, f := range s.files {
		if f.Streak > 0 {
			out = append(out, guard.Streak{Session: sessionOf(p), N: f.Streak, Last: f.LastRef})
		}
	}
	return out
}

// Unreadable is how many transcripts the last Refresh could not open.
func (s *Scanner) Unreadable() int { return s.unreadable }

// Scanned is whether a pass over the transcripts has ended: before it, the
// refusals are not measured, which is not the same as none.
func (s *Scanner) Scanned() bool { return s.scanned }

// Refusals is the gate refusals kept, per hour and gate, oldest first.
func (s *Scanner) Refusals() []guard.Count {
	out := make([]guard.Count, 0, len(s.refs))
	for k, n := range s.refs {
		out = append(out, guard.Count{Hour: k.Hour, Gate: k.Gate, N: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Hour != out[j].Hour {
			return out[i].Hour < out[j].Hour
		}
		return out[i].Gate < out[j].Gate
	})
	return out
}

func (s *Scanner) cachedRefs() []cachedRef {
	out := make([]cachedRef, 0, len(s.refs))
	for k, n := range s.refs {
		out = append(out, cachedRef{k.Hour, k.Gate, n})
	}
	return out
}
