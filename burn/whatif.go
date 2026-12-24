package burn

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// The what-if replay prices three changes against the turns that really ran:
// restarting long transcripts from a handoff, removing a share of the tool output
// before it enters the context, and rewriting a refused `cmd | head` instead of
// refusing it. It replays; it does not run a model. What a model would have done
// differently (looked again for what was removed, forgotten what a handoff left
// out) is not in the numbers, so each saving is an upper bound, and the extra turns
// that would cancel it are printed beside it.

// Costs assumed for a restart, besides reloading its base context.
const (
	handoffOut     = 2_000 // output tokens of the handoff note
	rereadPerTurn  = 2_000 // tokens a fresh transcript reads back per extra turn
	rereadTurnOut  = 300   // output tokens of such a turn
	pipelineReason = "instead of invoking a tool: a pipeline"
)

// ToolOut is one tool result as the model received it.
type ToolOut struct {
	Tool  string
	Bytes int64
}

// TraceTurn is a turn with what entered the context just before it.
type TraceTurn struct {
	Turn
	Results []ToolOut
	// Pipes are the shapes of the refused pipelines this turn follows.
	Pipes []string
}

// Trace is one transcript, replayable.
type Trace struct {
	Agent bool
	Turns []TraceTurn
}

type tracer struct {
	p     *parser
	names map[string]string
	cmds  map[string]string
	out   Trace
	res   []ToolOut
	pipes []string
}

func (t *tracer) fold(b []byte) {
	before := len(t.p.sum.Turns)
	t.p.fold(b)
	switch {
	case bytes.Contains(b, assistantMark):
		if len(t.p.sum.Turns) > before {
			t.out.Turns = append(t.out.Turns, TraceTurn{Results: t.res, Pipes: t.pipes})
			t.res, t.pipes = nil, nil
		}
		if bytes.Contains(b, toolUseMark) {
			t.calls(b)
		}
	case bytes.Contains(b, userMark) && bytes.Contains(b, resultMark):
		t.results(b)
	}
}

func (t *tracer) calls(b []byte) {
	var l line
	var items []struct {
		Type  string `json:"type"`
		ID    string `json:"id"`
		Name  string `json:"name"`
		Input struct {
			Command string `json:"command"`
		} `json:"input"`
	}
	if json.Unmarshal(b, &l) != nil {
		return
	}
	// An input whose command is no string leaves the item's other fields decoded.
	_ = json.Unmarshal(l.Message.Content, &items)
	for _, it := range items {
		if it.Type == "tool_use" {
			t.names[it.ID] = it.Name
			if it.Name == "Bash" {
				t.cmds[it.ID] = it.Input.Command
			}
		}
	}
}

func (t *tracer) results(b []byte) {
	var l line
	var items []struct {
		resultItem
		ID string `json:"tool_use_id"`
	}
	if json.Unmarshal(b, &l) != nil || json.Unmarshal(l.Message.Content, &items) != nil {
		return
	}
	for _, it := range items {
		if it.Type != "tool_result" {
			continue
		}
		text := resultText(it.Content)
		name := t.names[it.ID]
		if name == "" {
			name = "(unknown)"
		}
		t.res = append(t.res, ToolOut{Tool: name, Bytes: int64(len(text))})
		if cmd, ok := t.cmds[it.ID]; ok && strings.Contains(text, pipelineReason) && refusalGate(it.Content, it.IsError) != "" {
			t.pipes = append(t.pipes, PipelineShape(cmd))
		}
	}
}

// ReadTrace reads one transcript.
func ReadTrace(path string) (Trace, error) {
	f, err := os.Open(path)
	if err != nil {
		return Trace{}, err
	}
	defer f.Close()
	sum := locate(path)
	t := &tracer{p: &parser{sum: sum, idx: map[string]int{}}, names: map[string]string{}, cmds: map[string]string{}}
	_, err = readLines(f, t.fold)
	for i := range t.out.Turns {
		t.out.Turns[i].Turn = sum.Turns[i]
	}
	t.out.Agent = sum.AgentID != ""
	return t.out, err
}

// LoadTraces reads every transcript under root written at or after cutoff, workers
// at a time, and says how many could not be read.
func LoadTraces(root string, cutoff time.Time, workers int) (out []Trace, unreadable int) {
	var paths []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".jsonl") || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if info, err := d.Info(); err == nil && !info.ModTime().Before(cutoff) {
			paths = append(paths, p)
		}
		return nil
	})
	got := make([]Trace, len(paths))
	errs := make([]error, len(paths))
	var wg sync.WaitGroup
	slots := make(chan struct{}, max(workers, 1))
	for i, p := range paths {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			got[i], errs[i] = ReadTrace(p)
			<-slots
		}()
	}
	wg.Wait()
	for i := range got {
		if errs[i] != nil {
			unreadable++
			continue
		}
		out = append(out, got[i])
	}
	return out, unreadable
}

// Shapes of a refused pipeline.
const (
	ShapeSimple = "one command into head/tail"
	ShapeChain  = "head/tail inside a chain (cd, &&, ;)"
	ShapeOther  = "anything else (grep, wc, sort, $(), ...)"
)

var (
	headTail  = regexp.MustCompile(`^(head|tail)(\s+(-n\s*\d+|-\d+))?$`)
	harmless  = regexp.MustCompile(`2>&1|</dev/null|< /dev/null|2>/dev/null`)
	chainOnly = regexp.MustCompile(`&&|\|\||;|\n`)
)

// PipelineShape says whether a pipeline could be rewritten without knowing what it
// computes: only when each pipe ends in a plain head or tail.
func PipelineShape(cmd string) string {
	bare, ok := unquote(harmless.ReplaceAllString(cmd, ""))
	if !ok || strings.ContainsAny(bare, "`<>(){}") {
		return ShapeOther
	}
	segs := chainOnly.Split(bare, -1)
	for _, s := range segs {
		stages := strings.Split(s, "|")
		if strings.Contains(s, "&") || len(stages) > 2 ||
			len(stages) == 2 && !headTail.MatchString(strings.TrimSpace(stages[1])) {
			return ShapeOther
		}
	}
	if len(segs) > 1 {
		return ShapeChain
	}
	return ShapeSimple
}

// unquote replaces quoted text with a placeholder, so an operator inside it is not
// read as one. A substitution inside double quotes still runs: it reports !ok, as
// does a quote left open.
func unquote(s string) (string, bool) {
	var b strings.Builder
	var q byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && q != '\'':
			i++
			if q == 0 {
				b.WriteByte('_')
			}
		case q == 0 && (c == '\'' || c == '"'):
			q = c
			b.WriteByte('_')
		case c == q && q != 0:
			q = 0
		case q == '"' && (c == '`' || c == '$' && i+1 < len(s) && s[i+1] == '('):
			return "", false
		case q == 0:
			b.WriteByte(c)
		}
	}
	return b.String(), q == 0
}

// writeRate is what a token written to the cache on t costs: the lifetime t used, and
// the cheaper one when it wrote nothing, so that a saving stays an upper bound.
func writeRate(t Turn) float64 {
	if t.CW1 > 0 {
		return WCW1
	}
	return WCW5
}

// sent is turns without those recorded with no usage: a context of zero would look like
// a compaction. Their results and refusals belong to the next turn that was sent; with
// none after them, nothing was paid for them and they are dropped. A negative count,
// which only a damaged transcript holds, is none.
func sent(turns []TraceTurn) []TraceTurn {
	var out []TraceTurn
	var res []ToolOut
	var pipes []string
	for _, t := range turns {
		t.In, t.CW5, t.CW1, t.CR, t.Out = max(t.In, 0), max(t.CW5, 0), max(t.CW1, 0), max(t.CR, 0), max(t.Out, 0)
		res, pipes = append(res, t.Results...), append(pipes, t.Pipes...)
		if t.Ctx() > 0 {
			t.Results, t.Pipes = res, pipes
			out = append(out, t)
			res, pipes = nil, nil
		}
	}
	return out
}

// Policy is when a transcript is restarted: after Turns turns, or once its context
// is over Ctx. Zero means never on that ground.
type Policy struct {
	Turns int
	Ctx   int64
}

func (p Policy) String() string {
	if p.Turns > 0 {
		return fmt.Sprintf("every %d turns", p.Turns)
	}
	return fmt.Sprintf("context over %dk", p.Ctx/1000)
}

// Restart replays turns under p, a fresh transcript having to read back reread
// tokens, and returns the weighted tokens saved in the window (negative: lost) and
// the restarts made in it.
func Restart(turns []TraceTurn, p Policy, reread int64, in func(int64) bool) (saved float64, restarts int) {
	if len(turns) == 0 {
		return 0, 0
	}
	base := turns[0].Ctx()
	// A fresh transcript pays its base what this one paid: part of it was read from
	// the cache other transcripts share.
	baseCost := turnWeight(turns[0].Turn) - float64(turns[0].Out)*WOut
	sim, prev, since := base, base, 0
	for i, t := range turns {
		ctx := t.Ctx()
		if i > 0 {
			since++
			fresh := base + reread + handoffOut
			// On a context threshold, a restart that does not halve the context would
			// be due again at once: nobody would run that policy.
			if fresh < sim && (p.Turns > 0 && since >= p.Turns || p.Ctx > 0 && sim > p.Ctx && 2*fresh <= sim) {
				if in(t.T) {
					restarts++
					saved -= float64(sim)*WCR + handoffOut*WOut // the turn that writes the note
					saved -= baseCost + float64(reread+handoffOut)*writeRate(t.Turn)
					n := float64(reread) / rereadPerTurn
					saved -= n * ((float64(base)+float64(reread)/2)*WCR + rereadTurnOut*WOut)
				}
				sim, since = fresh, 0
			}
			switch {
			case ctx < prev/2: // really compacted here
				sim = min(sim, ctx)
			default:
				sim = max(sim+ctx-prev, 0)
			}
		}
		prev = ctx
		if in(t.T) {
			saved += lighter(t.Turn, ctx-sim, base)
		}
	}
	return saved, restarts
}

// lighter is what a turn costs less with n tokens fewer in its context, taken after
// the first base tokens, which stay. What was read from the cache beyond base goes
// first; on a cache miss there is none, and the n tokens were written again. A
// negative n costs reads: the first part takes all of it.
func lighter(t Turn, n, base int64) float64 {
	var w float64
	beyond := max(t.CR-base, 0)
	for _, part := range []struct {
		n int64
		w float64
	}{{beyond, WCR}, {t.CW1, WCW1}, {t.CW5, WCW5}, {t.In, WIn}, {t.CR - beyond, WCR}} {
		k := min(n, part.n)
		w += float64(k) * part.w
		n -= k
	}
	return w
}

// Compactions is what the restarts that really happened looked like: medians, in
// tokens. Growth is over the afterTurns turns that followed one; Usual is what the
// same transcripts grow by over as many turns on average. Their difference is what a
// restarted transcript reads back.
type Compactions struct {
	N, Agents                          int
	Base, Before, After, Growth, Usual int64
}

const afterTurns = 20

func compactions(traces []Trace, in func(int64) bool) (c Compactions) {
	var base, before, after, growth, usual []int64
	for _, tr := range traces {
		var prev, grew int64
		var at []int
		for i, t := range tr.Turns {
			ctx := t.Ctx()
			if ctx < prev/2 {
				at = append(at, i)
			} else if i > 0 {
				grew += max(ctx-prev, 0)
			}
			prev = ctx
		}
		for k, i := range at {
			end := i + afterTurns
			if !in(tr.Turns[i].T) || end >= len(tr.Turns) || k+1 < len(at) && at[k+1] <= end {
				continue // too short a life after it to say
			}
			c.N++
			if tr.Agent {
				c.Agents++
			}
			base = append(base, tr.Turns[0].Ctx())
			before = append(before, tr.Turns[i-1].Ctx())
			after = append(after, tr.Turns[i].Ctx())
			growth = append(growth, tr.Turns[end].Ctx()-tr.Turns[i].Ctx())
			usual = append(usual, grew*afterTurns/int64(len(tr.Turns)))
		}
	}
	c.Base, c.Before, c.After, c.Growth, c.Usual = median(base), median(before), median(after), median(growth), median(usual)
	return c
}

func median(v []int64) int64 {
	if len(v) == 0 {
		return 0
	}
	slices.Sort(v)
	return v[len(v)/2]
}

// ToolCost is what the output of one tool cost: written once, then read again by
// every later turn until the context was compacted.
type ToolCost struct {
	Tool    string
	Results int64
	Tokens  int64
	Written float64
	Reread  float64
}

// Weighted is the whole cost.
func (c ToolCost) Weighted() float64 { return c.Written + c.Reread }

// toolCosts folds one transcript into by. The tokens are estimated from bytes, and
// never more than the context grew by.
func toolCosts(turns []TraceTurn, by map[string]*ToolCost, in func(int64) bool) {
	live := map[string]int64{}
	var prev int64
	for _, t := range turns {
		ctx := t.Ctx()
		if ctx < prev/2 {
			clear(live)
		}
		if in(t.T) {
			var all int64
			for _, n := range live {
				all += n
			}
			if all > 0 {
				w := lighter(t.Turn, all, turns[0].Ctx())
				for name, n := range live {
					by[name].Reread += w * float64(n) / float64(all)
				}
			}
		}
		var est int64
		for _, r := range t.Results {
			est += r.Bytes / BytesPerToken
		}
		scale := 1.0
		if grew := max(ctx-prev, 0); est > grew {
			scale = float64(grew) / float64(est)
		}
		rate := writeRate(t.Turn)
		for _, r := range t.Results {
			c := by[r.Tool]
			if c == nil {
				c = &ToolCost{Tool: r.Tool}
				by[r.Tool] = c
			}
			n := int64(float64(r.Bytes/BytesPerToken) * scale)
			live[r.Tool] += n
			if in(t.T) {
				c.Results++
				c.Tokens += n
				c.Written += float64(n) * rate
			}
		}
		prev = ctx
	}
}

// SplitRow is one restart policy at one reread size.
type SplitRow struct {
	Policy          Policy
	Reread          int64
	Restarts        int
	Agents, Session float64 // weighted tokens saved in sub-agents and in sessions
}

// PipeRow is one shape of refused pipeline and what the turn after it cost.
type PipeRow struct {
	Shape    string
	Refused  int64
	Weighted float64
}

// WhatIf is the replay of a window.
type WhatIf struct {
	From, To    time.Time
	Transcripts int
	Unreadable  int
	Total       Tally
	Tools       []ToolCost // heaviest first
	Splits      []SplitRow
	Pipes       []PipeRow
	Compacted   Compactions
}

// Policies and reread sizes replayed.
var (
	policies = []Policy{{Turns: 200}, {Turns: 500}, {Turns: 1000}, {Turns: 1500}, {Ctx: 60_000}, {Ctx: 80_000}, {Ctx: 100_000}, {Ctx: 120_000}}
	rereads  = []int64{5_000, 20_000, 40_000}
)

// Replay prices the three changes over the turns from from to to.
func Replay(traces []Trace, unreadable int, from, to time.Time) *WhatIf {
	w := &WhatIf{From: from, To: to, Transcripts: len(traces), Unreadable: unreadable}
	in := func(t int64) bool { return t >= from.Unix() && t <= to.Unix() }
	// The total counts every turn, as burn does; the rest only those that were sent.
	clean := make([]Trace, len(traces))
	for i, tr := range traces {
		for _, t := range tr.Turns {
			if in(t.T) {
				w.Total.add(t.Turn)
			}
		}
		clean[i] = tr
		clean[i].Turns = sent(tr.Turns)
	}
	traces = clean
	w.Compacted = compactions(traces, in)
	tools := map[string]*ToolCost{}
	pipes := map[string]*PipeRow{}
	for _, s := range []string{ShapeSimple, ShapeChain, ShapeOther} {
		pipes[s] = &PipeRow{Shape: s}
	}
	for _, tr := range traces {
		toolCosts(tr.Turns, tools, in)
		for _, t := range tr.Turns {
			if !in(t.T) {
				continue
			}
			for _, s := range t.Pipes {
				pipes[s].Refused++
				// Refused in parallel, they share the one turn that retries them.
				pipes[s].Weighted += turnWeight(t.Turn) / float64(len(t.Pipes))
			}
		}
	}
	for _, c := range tools {
		w.Tools = append(w.Tools, *c)
	}
	sort.Slice(w.Tools, func(i, j int) bool {
		a, b := w.Tools[i], w.Tools[j]
		if a.Weighted() != b.Weighted() {
			return a.Weighted() > b.Weighted()
		}
		return a.Tool < b.Tool
	})
	for _, p := range policies {
		for _, rr := range rereads {
			row := SplitRow{Policy: p, Reread: rr}
			for _, tr := range traces {
				s, n := Restart(tr.Turns, p, rr, in)
				row.Restarts += n
				if tr.Agent {
					row.Agents += s
				} else {
					row.Session += s
				}
			}
			w.Splits = append(w.Splits, row)
		}
	}
	w.Pipes = []PipeRow{*pipes[ShapeSimple], *pipes[ShapeChain], *pipes[ShapeOther]}
	return w
}

// compressible are the tools whose output a compressor of reads and shell output
// (lean-ctx, RTK) stands in front of.
var compressible = map[string]bool{"Bash": true, "Read": true, "Grep": true, "Glob": true}

// RenderWhatIf prints the replay.
func RenderWhatIf(out io.Writer, w *WhatIf) {
	total := w.Total.Weighted()
	perTurn := 0.0
	if w.Total.Turns > 0 {
		perTurn = total / float64(w.Total.Turns)
	}
	fmt.Fprintf(out, "replayed %s to %s: %d transcripts (%d unreadable), %d turns, %s weighted, %s a turn\n",
		w.From.Format("2006-01-02 15:04"), w.To.Format("2006-01-02 15:04"), w.Transcripts, w.Unreadable, w.Total.Turns, Num(int64(total)), Num(int64(perTurn)))
	fmt.Fprintln(out, "every saving is an upper bound: a replay cannot see the work a model would redo")

	fmt.Fprintln(out, "\nTOOL OUTPUT (estimated, 4 bytes a token)")
	fmt.Fprintf(out, "  %-26s %8s %9s %9s %9s %7s\n", "tool", "results", "tokens", "written", "reread", "share")
	var comp float64
	for i, c := range w.Tools {
		if compressible[c.Tool] {
			comp += c.Weighted()
		}
		if i < 12 {
			fmt.Fprintf(out, "  %-26s %8d %9s %9s %9s %6.1f%%\n", trunc(c.Tool, 26), c.Results, Num(c.Tokens), Num(int64(c.Written)), Num(int64(c.Reread)), pctF(c.Weighted(), total))
		}
	}
	fmt.Fprintln(out, "\nCOMPRESSING Bash, Read, Grep and Glob output")
	for _, r := range []float64{0.20, 0.384, 0.60, 0.95} {
		s := comp * r
		extra := 0.0
		if perTurn > 0 {
			extra = s / perTurn
		}
		fmt.Fprintf(out, "  %4.1f%% removed: saves %9s (%5.1f%%), cancelled by %.0f more turns (+%.1f%%)\n", 100*r, Num(int64(s)), pctF(s, total), extra, pctF(extra, float64(w.Total.Turns)))
	}

	fmt.Fprintln(out, "\nRESTARTING FROM A HANDOFF (negative: costs more)")
	fmt.Fprintf(out, "  %-20s %7s %9s %10s %7s %10s %7s\n", "restart", "reread", "restarts", "agents", "", "sessions", "")
	for _, s := range w.Splits {
		fmt.Fprintf(out, "  %-20s %6dk %9d %10s %6.1f%% %10s %6.1f%%\n", s.Policy, s.Reread/1000, s.Restarts,
			signedNum(s.Agents), pctF(s.Agents, total), signedNum(s.Session), pctF(s.Session, total))
	}

	c := w.Compacted
	fmt.Fprintf(out, "  real compactions: %d (%d in agents); median context %s first turn, %s before, %s after; next %d turns grew it by %s, against %s usually\n",
		c.N, c.Agents, Num(c.Base), Num(c.Before), Num(c.After), afterTurns, Num(c.Growth), Num(c.Usual))

	fmt.Fprintln(out, "\nREFUSED PIPELINES, and the turn that followed")
	for _, p := range w.Pipes {
		fmt.Fprintf(out, "  %-42s %6d %9s %5.2f%%\n", p.Shape, p.Refused, Num(int64(p.Weighted)), pctF(p.Weighted, total))
	}
}
