// Package burn attributes the tokens a Claude Code installation spends: per
// session and per sub-agent, by category and model, and the share caused by the
// harness itself (gate refusals that force a retry, notifications that wake a big
// context for nothing, the fixed cost of starting a sub-agent, text injected by
// hooks, turns run on a huge context).
//
// The transcript format is undocumented; the fields relied on are the ones the
// code below decodes (see the line type): assistant entries' message.id,
// message.model, message.usage.{input_tokens, cache_creation_input_tokens,
// cache_creation.ephemeral_5m/1h_input_tokens, cache_read_input_tokens,
// output_tokens}, timestamp, isApiErrorMessage; user entries' tool_result items
// (is_error + text) and <task-notification> texts; attachment entries of type
// hook_additional_context and hook_blocking_error. Sub-agent transcripts live in
// <session>/subagents/agent-<id>.jsonl with an agent-<id>.meta.json beside them.
package burn

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-agentsync/agentscope/guard"
)

// maxLine bounds a line that is decoded: a longer one is skipped, never parsed.
const maxLine = 8 << 20

// PermissionDeny is the gate name of a refusal by a permission rule, not a hook.
const PermissionDeny = "permission-deny"

// Turn is one assistant message (one API call), counted once however many
// transcript lines it was streamed over.
type Turn struct {
	T     int64  `json:"t"`
	Model string `json:"m"`
	In    int64  `json:"i"`
	CW5   int64  `json:"w5,omitempty"`
	CW1   int64  `json:"w1,omitempty"`
	CR    int64  `json:"r,omitempty"`
	Out   int64  `json:"o"`
	// Tool is whether the message called a tool.
	Tool bool `json:"tl,omitempty"`
	// Cause is the gate whose refusal this turn followed, "" for none.
	Cause string `json:"c,omitempty"`
	// Idle marks a turn run for a task notification that led to no tool call.
	Idle bool `json:"id,omitempty"`
	// Carried is the estimated tokens of hook-injected text sitting in the context
	// this turn read from the cache.
	Carried int64 `json:"k,omitempty"`
}

// Ctx is the context the call ran on: everything it sent or read.
func (t Turn) Ctx() int64 { return t.In + t.CW5 + t.CW1 + t.CR }

// Inject is one hook output added to the context.
type Inject struct {
	T     int64  `json:"t"`
	Hook  string `json:"h"`
	Bytes int64  `json:"b"`
}

// FileSummary is what one transcript contributes; it is what the cache keeps.
type FileSummary struct {
	Session string   `json:"s"`
	Project string   `json:"p,omitempty"`
	AgentID string   `json:"a,omitempty"` // "" for a session's own transcript
	Kind    string   `json:"k,omitempty"` // a sub-agent's type
	Desc    string   `json:"d,omitempty"`
	Turns   []Turn   `json:"u,omitempty"`
	Injects []Inject `json:"j,omitempty"`
	// Wakes are the times of the task notifications read.
	Wakes []int64 `json:"n,omitempty"`
	// Skipped counts lines over maxLine.
	Skipped int `json:"x,omitempty"`
}

// BytesPerToken is the ratio used to turn injected bytes into an estimated token
// count; the transcripts record bytes, not tokens, for hook output.
const BytesPerToken = 4

type usage struct {
	In     int64 `json:"input_tokens"`
	CW     int64 `json:"cache_creation_input_tokens"`
	CR     int64 `json:"cache_read_input_tokens"`
	Out    int64 `json:"output_tokens"`
	Detail struct {
		M5 int64 `json:"ephemeral_5m_input_tokens"`
		H1 int64 `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
}

type line struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	APIError  bool   `json:"isApiErrorMessage"`
	Message   struct {
		ID      string          `json:"id"`
		Model   string          `json:"model"`
		Usage   usage           `json:"usage"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	Attachment struct {
		Type          string          `json:"type"`
		HookName      string          `json:"hookName"`
		Content       json.RawMessage `json:"content"`
		BlockingError struct {
			Command string `json:"command"`
		} `json:"blockingError"`
	} `json:"attachment"`
}

type resultItem struct {
	Type    string          `json:"type"`
	IsError bool            `json:"is_error"`
	Content json.RawMessage `json:"content"`
}

var (
	assistantMark = []byte(`"type":"assistant"`)
	userMark      = []byte(`"type":"user"`)
	attachMark    = []byte(`"type":"attachment"`)
	toolUseMark   = []byte(`"type":"tool_use"`)
	resultMark    = []byte(`"tool_result"`)
	notifyMark    = [][]byte{[]byte(`"<task-notification>`), []byte("\"\\u003ctask-notification\\u003e")}
	injectMark    = []byte(`hook_additional_context`)
	blockMark     = []byte(`hook_blocking_error`)
	refuseMarks   = [][]byte{[]byte(`hook error`), []byte(`permissionDecision`), []byte(`Permission `)}
)

func hasAny(b []byte, marks [][]byte) bool {
	for _, m := range marks {
		if bytes.Contains(b, m) {
			return true
		}
	}
	return false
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

// refusalGate names the gate behind a tool result that was refused: a hook's
// (as guard attributes it) or a permission rule's. "" when it was no refusal.
func refusalGate(raw json.RawMessage, isError bool) string {
	text := resultText(raw)
	if body, ok := guard.Refusal(text, isError); ok {
		return guard.Attribute(body)
	}
	if isError && (strings.HasPrefix(text, "Permission to use") || strings.HasPrefix(text, "Permission for this action")) {
		return PermissionDeny
	}
	return ""
}

// parser folds the lines of one transcript, in order.
type parser struct {
	sum   *FileSummary
	idx   map[string]int // message id -> index in sum.Turns
	retry string         // the gate whose refusal the next assistant message follows
	// A task notification opens a chain: the assistant messages that follow it up
	// to the next real user message. A chain with no tool call is an idle wake.
	wake      bool
	chain     []int
	chainTool bool
	// cum is the estimated tokens injected by hooks and still in the context.
	cum     int64
	prevCtx int64
}

func (p *parser) endChain() {
	if p.wake && len(p.chain) > 0 && !p.chainTool {
		for _, i := range p.chain {
			p.sum.Turns[i].Idle = true
		}
	}
	p.wake, p.chain, p.chainTool = false, nil, false
}

func (p *parser) assistant(b []byte) {
	var l line
	if json.Unmarshal(b, &l) != nil || l.APIError || l.Message.ID == "" {
		return
	}
	tool := bytes.Contains(b, toolUseMark)
	u := l.Message.Usage
	cw5, cw1 := u.Detail.M5, u.Detail.H1
	if cw5+cw1 == 0 {
		cw5 = u.CW // no 5m/1h split recorded: the 5 minute rate is the default
	}
	if i, ok := p.idx[l.Message.ID]; ok {
		// A streamed message: later lines carry the same or a fuller usage.
		t := &p.sum.Turns[i]
		t.In, t.CW5, t.CW1 = max(t.In, u.In), max(t.CW5, cw5), max(t.CW1, cw1)
		t.CR, t.Out = max(t.CR, u.CR), max(t.Out, u.Out)
		if tool && !t.Tool {
			t.Tool = true
			if p.wake {
				p.chainTool = true
			}
		}
		return
	}
	at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
	if err != nil {
		return
	}
	t := Turn{T: at.Unix(), Model: l.Message.Model, In: u.In, CW5: cw5, CW1: cw1, CR: u.CR, Out: u.Out, Tool: tool, Cause: p.retry}
	p.retry = ""
	if ctx := t.Ctx(); p.prevCtx > 0 && ctx < p.prevCtx/2 {
		p.cum = 0 // the context was compacted: what hooks injected went with it
	}
	t.Carried = p.cum
	p.prevCtx = t.Ctx()
	p.idx[l.Message.ID] = len(p.sum.Turns)
	if p.wake {
		p.chain = append(p.chain, len(p.sum.Turns))
		p.chainTool = p.chainTool || tool
	}
	p.sum.Turns = append(p.sum.Turns, t)
}

func (p *parser) user(b []byte) {
	if !bytes.Contains(b, resultMark) {
		// A real message from the user, or a notification: it ends the chain before.
		p.endChain()
		p.retry = ""
		if hasAny(b, notifyMark) {
			p.wake = true
			var l line
			if json.Unmarshal(b, &l) == nil {
				if at, err := time.Parse(time.RFC3339Nano, l.Timestamp); err == nil {
					p.sum.Wakes = append(p.sum.Wakes, at.Unix())
				}
			}
		}
		return
	}
	if !hasAny(b, refuseMarks) {
		return
	}
	var l line
	if json.Unmarshal(b, &l) != nil {
		return
	}
	var items []resultItem
	if json.Unmarshal(l.Message.Content, &items) != nil {
		return
	}
	for _, it := range items {
		if it.Type != "tool_result" {
			continue
		}
		if g := refusalGate(it.Content, it.IsError); g != "" {
			p.retry = g
			return
		}
	}
}

func (p *parser) attachment(b []byte) {
	hook := bytes.Contains(b, injectMark)
	if !hook && !bytes.Contains(b, blockMark) {
		return
	}
	var l line
	if json.Unmarshal(b, &l) != nil {
		return
	}
	if l.Attachment.Type == "hook_blocking_error" {
		p.retry = guard.StopGate(l.Attachment.BlockingError.Command)
		return
	}
	if l.Attachment.Type != "hook_additional_context" {
		return
	}
	var parts []string
	if json.Unmarshal(l.Attachment.Content, &parts) != nil {
		return
	}
	var n int64
	for _, s := range parts {
		n += int64(len(s))
	}
	at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
	if err != nil || n == 0 {
		return
	}
	p.cum += n / BytesPerToken
	p.sum.Injects = append(p.sum.Injects, Inject{T: at.Unix(), Hook: l.Attachment.HookName, Bytes: n})
}

func (p *parser) fold(b []byte) {
	switch {
	case bytes.Contains(b, assistantMark):
		p.assistant(b)
	case bytes.Contains(b, userMark):
		p.user(b)
	case bytes.Contains(b, attachMark):
		p.attachment(b)
	}
}

// readLines calls fn for every line of r; a line over maxLine is counted in
// skipped and not passed.
func readLines(r io.Reader, fn func([]byte)) (skipped int, err error) {
	br := bufio.NewReaderSize(r, 1<<20)
	var buf []byte
	over := false
	for {
		frag, isPrefix, err := br.ReadLine()
		if false && (err != nil) {
			if err == io.EOF {
				err = nil
			}
			return skipped, err
		}
		if !over && len(buf)+len(frag) > maxLine {
			over, buf = true, nil
		}
		if !over {
			buf = append(buf, frag...)
		}
		if isPrefix {
			continue
		}
		if over {
			skipped++
		} else {
			fn(buf)
		}
		buf, over = buf[:0], false
	}
}

// Summarize reads one transcript. The session, project and sub-agent fields come
// from where the file is.
func Summarize(path string) (*FileSummary, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sum := locate(path)
	p := &parser{sum: sum, idx: map[string]int{}}
	sum.Skipped, err = readLines(f, p.fold)
	p.endChain()
	return sum, err
}

// locate says whose transcript a path is: <project>/<session>.jsonl is a session's
// own; <project>/<session>/subagents/agent-<id>.jsonl is a sub-agent's.
func locate(path string) *FileSummary {
	dir := filepath.Dir(path)
	base := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	if filepath.Base(dir) != "subagents" {
		return &FileSummary{Session: base, Project: filepath.Base(dir)}
	}
	s := &FileSummary{
		Session: filepath.Base(filepath.Dir(dir)),
		Project: filepath.Base(filepath.Dir(filepath.Dir(dir))),
		AgentID: strings.TrimPrefix(base, "agent-"),
	}
	if raw, err := os.ReadFile(filepath.Join(dir, base+".meta.json")); err == nil {
		var m struct {
			Type string `json:"agentType"`
			Desc string `json:"description"`
		}
		if json.Unmarshal(raw, &m) == nil {
			s.Kind, s.Desc = m.Type, m.Desc
		}
	}
	return s
}
