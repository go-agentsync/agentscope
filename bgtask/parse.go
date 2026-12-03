// Package bgtask reads the background tasks (shells and sub-agents) a session
// launched from its transcript, and builds the Diagnostics tab's view of them.
//
// What is read is undocumented Claude Code internals, measured over real
// transcripts (see the README): the launch is an assistant tool_use with
// run_in_background, answered by a tool result whose toolUseResult carries
// backgroundTaskId (a shell) or agentId with status async_launched (a sub-agent);
// each state change is a <task-notification> that Claude Code writes several
// times (a queue-operation enqueue, a dequeue, an attachment, sometimes a user
// entry): only the enqueue is read, so a notification is counted once.
package bgtask

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/go-gitsafe/gitsafe/redact"
)

// MaxText bounds every text kept from a transcript, in runes.
const MaxText = 120

// maxRing is how many launches waiting for their result a transcript keeps.
const maxRing = 32

// Ops of an event.
const (
	OpLaunch = "launch"
	OpNotify = "notify"
)

// Classes of a notification.
const (
	ClassWaiting  = "waiting"  // an agent parked on its own background work
	ClassFinished = "finished" // done, or came to rest
	ClassFailed   = "failed"
	ClassStopped  = "stopped"
)

// Event is one launch or one notification, as kept on disk.
type Event struct {
	T       int64  `json:"t"` // Unix seconds
	Session string `json:"s"`
	Proj    string `json:"p,omitempty"` // the transcript directory's name
	Op      string `json:"o"`
	ID      string `json:"i"`
	Kind    string `json:"k"` // bash or agent
	Title   string `json:"ti,omitempty"`
	Waits   string `json:"w,omitempty"`
	Class   string `json:"c,omitempty"`
	Quota   bool   `json:"q,omitempty"` // a failure on a quota limit
	Detail  string `json:"d,omitempty"` // a failure's own words
}

// Pending is a background launch whose result has not been read yet: the
// description and what it waits on, both already redacted.
type Pending struct {
	ToolUse string `json:"u"`
	Title   string `json:"t,omitempty"`
	Waits   string `json:"w,omitempty"`
	Agent   bool   `json:"a,omitempty"`
}

var (
	markBg     = []byte(`run_in_background`)
	markTaskID = []byte(`backgroundTaskId`)
	markAsync  = []byte(`async_launched`)
	markNote   = []byte(`<task-notification>`)
)

type entry struct {
	Type      string `json:"type"`
	Operation string `json:"operation"`
	Timestamp string `json:"timestamp"`
	// Content is a string for a queue operation.
	Content json.RawMessage `json:"content"`
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	ToolUseResult json.RawMessage `json:"toolUseResult"`
}

type item struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	ToolUseID string `json:"tool_use_id"`
	Input     struct {
		Command     string `json:"command"`
		Description string `json:"description"`
		Background  bool   `json:"run_in_background"`
	} `json:"input"`
}

type launchResult struct {
	TaskID      string `json:"backgroundTaskId"`
	AgentID     string `json:"agentId"`
	Status      string `json:"status"`
	Description string `json:"description"`
}

// Parse reads one transcript line of session (in the transcript directory proj)
// and returns the events it holds, if any. pend is the transcript's launches
// waiting for their result (at most maxRing, oldest dropped). home is written "~".
func Parse(line []byte, session, proj, home string, pend *[]Pending) []Event {
	if bytes.Contains(line, markNote) {
		return parseNote(line, session, proj, home)
	}
	if bytes.Contains(line, markTaskID) || bytes.Contains(line, markAsync) {
		if evs := parseLaunch(line, session, proj, home, pend); evs != nil {
			return evs
		}
	}
	if bytes.Contains(line, markBg) {
		parseUse(line, home, pend)
	}
	return nil
}

func parseUse(line []byte, home string, pend *[]Pending) {
	var e entry
	if json.Unmarshal(line, &e) != nil || e.Type != "assistant" {
		return
	}
	var items []item
	if json.Unmarshal(e.Message.Content, &items) != nil {
		return
	}
	for _, it := range items {
		if it.Type != "tool_use" || !it.Input.Background || it.ID == "" {
			continue
		}
		p := Pending{ToolUse: it.ID, Agent: it.Name != "Bash"}
		p.Title = Clip(firstNonEmpty(it.Input.Description, it.Input.Command), home, MaxText)
		p.Waits = Clip(WaitsOn(it.Input.Command), home, MaxText)
		*pend = append(*pend, p)
		if len(*pend) > maxRing {
			*pend = (*pend)[len(*pend)-maxRing:]
		}
	}
}

func parseLaunch(line []byte, session, proj, home string, pend *[]Pending) []Event {
	var e entry
	if json.Unmarshal(line, &e) != nil || e.Type != "user" {
		return nil
	}
	at, err := time.Parse(time.RFC3339Nano, e.Timestamp)
	if err != nil {
		return nil
	}
	var r launchResult
	if json.Unmarshal(e.ToolUseResult, &r) != nil {
		return nil
	}
	ev := Event{T: at.Unix(), Session: session, Proj: proj, Op: OpLaunch}
	switch {
	case r.TaskID != "":
		ev.ID, ev.Kind = r.TaskID, "bash"
	case r.AgentID != "" && r.Status == "async_launched":
		ev.ID, ev.Kind = r.AgentID, "agent"
		ev.Title = Clip(r.Description, home, MaxText)
	default:
		return nil
	}
	var items []item
	if json.Unmarshal(e.Message.Content, &items) == nil {
		for _, it := range items {
			if it.Type != "tool_result" {
				continue
			}
			for i, p := range *pend {
				if p.ToolUse == it.ToolUseID {
					if ev.Title == "" {
						ev.Title = p.Title
					}
					ev.Waits = p.Waits
					*pend = append((*pend)[:i], (*pend)[i+1:]...)
					break
				}
			}
		}
	}
	return []Event{ev}
}

func parseNote(line []byte, session, proj, home string) []Event {
	var e entry
	if json.Unmarshal(line, &e) != nil || e.Type != "queue-operation" || e.Operation != "enqueue" {
		return nil
	}
	var content string
	if json.Unmarshal(e.Content, &content) != nil || !strings.HasPrefix(content, "<task-notification>") {
		return nil
	}
	at, err := time.Parse(time.RFC3339Nano, e.Timestamp)
	id := tag(content, "task-id")
	if err != nil || id == "" {
		return nil
	}
	summary, status := tag(content, "summary"), tag(content, "status")
	ev := Event{T: at.Unix(), Session: session, Proj: proj, Op: OpNotify, ID: id, Kind: "bash"}
	if strings.HasPrefix(summary, "Agent") {
		ev.Kind = "agent"
	}
	switch {
	case strings.Contains(summary, "waiting on its own background work"):
		ev.Class = ClassWaiting
	case status == "failed", strings.Contains(summary, "came to rest with an error"):
		ev.Class = ClassFailed
	case status == "killed", status == "stopped":
		ev.Class = ClassStopped
	case status == "completed":
		ev.Class = ClassFinished
	default:
		return nil // a status this reader does not know is not guessed
	}
	if ev.Class == ClassFailed {
		ev.Quota = strings.Contains(summary, "hit your") && strings.Contains(summary, "limit")
		d := summary
		if i := strings.Index(d, " failed: "); i >= 0 {
			d = d[i+len(" failed: "):]
		}
		ev.Detail = Clip(d, home, MaxText)
	}
	return []Event{ev}
}

// tag is the text of the first <name>...</name> of s, "" when there is none.
func tag(s, name string) string {
	open, end := "<"+name+">", "</"+name+">"
	i := strings.Index(s, open)
	if i < 0 {
		return ""
	}
	i += len(open)
	j := strings.Index(s[i:], end)
	if j < 0 {
		return ""
	}
	return strings.TrimSpace(s[i : i+j])
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

var (
	rePrwait    = regexp.MustCompile(`\bprwait\b.*?(?:-repo|--repo)[ =]+([\w.-]+/[\w.-]+)\s+(\S+)`)
	reRatewait  = regexp.MustCompile(`\bratewait\b.*?--rest[ =]+(\d+)`)
	reClaimWait = regexp.MustCompile(`\bagentsync\s+claim\b.*?--wait.*?([\w.-]+/[\w.-]+)\s*$`)
)

// WaitsOn says what a waiting verb of the fleet in a command waits for: "PR
// o/r#n" for prwait, "REST budget >= N" for ratewait, "lease o/r" for
// agentsync claim --wait. "" when the command waits on none of them.
func WaitsOn(cmd string) string {
	if m := rePrwait.FindStringSubmatch(cmd); m != nil {
		return "PR " + m[1] + "#" + strings.TrimLeft(m[2], "@!")
	}
	if m := reRatewait.FindStringSubmatch(cmd); m != nil {
		return "REST budget >= " + m[1]
	}
	if m := reClaimWait.FindStringSubmatch(strings.TrimSpace(cmd)); m != nil {
		return "lease " + m[1]
	}
	return ""
}

// Clip is what is kept of a text from a transcript: passed through gitsafe's
// redaction so a token-shaped string never reaches the cache or the screen, the
// home directory written "~", white space collapsed, capped at n runes.
func Clip(s, home string, n int) string {
	if s == "" {
		return ""
	}
	s = redact.New().String(s)
	if home != "" && home != "/" {
		s = strings.ReplaceAll(s, home, "~")
	}
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		s = string(r[:n-1]) + "…"
	}
	return s
}
