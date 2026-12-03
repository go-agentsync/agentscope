package burn

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// Weights turn the four token categories into input-equivalent tokens, in the
// ratios the API prices them at (cache write 5 minutes 1.25x, 1 hour 2x, cache read
// 0.1x, output 5x of an input token). The percentages of a report are shares of
// this weighted total: raw token counts would call a cache read as heavy as an
// output token.
const (
	WIn  = 1.0
	WCW5 = 1.25
	WCW1 = 2.0
	WCR  = 0.1
	WOut = 5.0
)

// Context sizes above which a turn is counted as run on a huge context.
const (
	Big  = 150_000
	Huge = 250_000
)

// Tally is tokens by category.
type Tally struct {
	Turns int64 `json:"turns"`
	In    int64 `json:"input"`
	CW5   int64 `json:"cache_write_5m"`
	CW1   int64 `json:"cache_write_1h"`
	CR    int64 `json:"cache_read"`
	Out   int64 `json:"output"`
}

func (t *Tally) add(u Turn) {
	t.Turns++
	t.In += u.In
	t.CW5 += u.CW5
	t.CW1 += u.CW1
	t.CR += u.CR
	t.Out += u.Out
}

// Total is the raw tokens of every category.
func (t Tally) Total() int64 { return t.In + t.CW5 + t.CW1 + t.CR + t.Out }

// Weighted is the tokens in input-equivalents.
func (t Tally) Weighted() float64 {
	return float64(t.In)*WIn + float64(t.CW5)*WCW5 + float64(t.CW1)*WCW1 + float64(t.CR)*WCR + float64(t.Out)*WOut
}

// Consumer is one transcript's tokens: a session's own, or one sub-agent's.
type Consumer struct {
	Kind    string `json:"kind"` // "session" or "agent"
	Session string `json:"session"`
	Project string `json:"project"`
	AgentID string `json:"agent_id,omitempty"`
	Type    string `json:"agent_type,omitempty"`
	Desc    string `json:"description,omitempty"`
	Tally
	Models []string `json:"models"`
	// Over150 and Over250 are the turns run on a context above Big and Huge.
	Over150 int64 `json:"turns_over_150k"`
	Over250 int64 `json:"turns_over_250k"`
}

// Label names the consumer for the listing.
func (c Consumer) Label() string {
	if c.Kind == "agent" {
		return "agent " + c.Type + " " + trunc(c.Desc, 34) + " [" + short(c.Session) + "]"
	}
	return "session " + short(c.Session) + " " + projectName(c.Project)
}

// Part is one line of a class's breakdown.
type Part struct {
	Name     string  `json:"name"`
	Turns    int64   `json:"turns"`
	Tokens   int64   `json:"tokens"`
	Weighted float64 `json:"weighted"`
}

// Class is one cause of waste: the turns it made, the tokens they cost, and who
// is the largest part. Classes overlap (a retry may also run on a huge context).
type Class struct {
	Name     string  `json:"name"`
	Turns    int64   `json:"turns"`
	Tokens   int64   `json:"tokens"`
	Weighted float64 `json:"weighted"`
	Pct      float64 `json:"pct_of_total"`
	Top      string  `json:"top_offender"`
	Parts    []Part  `json:"breakdown,omitempty"`
}

// Report is the attribution of a window of transcripts.
type Report struct {
	From, To  time.Time
	Total     Tally
	ByModel   map[string]Tally
	Consumers []Consumer // heaviest first
	Classes   []Class
	Agents    int // sub-agents started in the window
	Wakes     int
	Stats     Stats
	Miss      CacheMiss
}

// Class names, in report order.
const (
	ClassRetry     = "retry after a gate refusal"
	ClassIdle      = "idle wake (notification, no tool call)"
	ClassFixed     = "agent fixed cost (first turn)"
	ClassInject    = "hook injection (estimate)"
	ClassBig       = "turns on context > 150k"
	ClassHuge      = "turns on context > 250k"
	unknownSession = "(none)"
)

type partSet map[string]*Part

func (ps partSet) add(name string, turns, tokens int64, w float64) {
	p := ps[name]
	if p == nil {
		p = &Part{Name: name}
		ps[name] = p
	}
	p.Turns += turns
	p.Tokens += tokens
	p.Weighted += w
}

func (ps partSet) sorted() []Part {
	out := make([]Part, 0, len(ps))
	for _, p := range ps {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Weighted != out[j].Weighted {
			return out[i].Weighted > out[j].Weighted
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func finishClass(name string, turns, tokens int64, w float64, ps partSet, total float64) Class {
	c := Class{Name: name, Turns: turns, Tokens: tokens, Weighted: w, Parts: ps.sorted()}
	if total > 0 {
		c.Pct = 100 * w / total
	}
	c.Top = "-"
	if len(c.Parts) > 0 {
		c.Top = c.Parts[0].Name
	}
	return c
}

func turnWeight(t Turn) float64 {
	var x Tally
	x.add(t)
	return x.Weighted()
}

func turnTokens(t Turn) int64 {
	var x Tally
	x.add(t)
	return x.Total()
}

// Build attributes the turns of sums made at or after from and up to to.
func Build(sums []*FileSummary, from, to time.Time, st Stats) *Report {
	r := &Report{From: from, To: to, ByModel: map[string]Tally{}, Stats: st}
	lo, hi := from.Unix(), to.Unix()
	in := func(t int64) bool { return t >= lo && t <= hi }
	retry, idle, fixed, inject, big, huge := partSet{}, partSet{}, partSet{}, partSet{}, partSet{}, partSet{}
	var cls [6]struct {
		turns, tokens int64
		w             float64
	}
	for _, s := range sums {
		c := Consumer{Kind: "session", Session: s.Session, Project: s.Project, AgentID: s.AgentID, Type: s.Kind, Desc: s.Desc}
		if s.AgentID != "" {
			c.Kind = "agent"
		}
		models := map[string]bool{}
		for _, t := range s.Wakes {
			if in(t) {
				r.Wakes++
			}
		}
		sess := short(s.Session)
		for i, t := range s.Turns {
			if !in(t.T) {
				continue
			}
			c.add(t)
			m := r.ByModel[t.Model]
			m.add(t)
			r.ByModel[t.Model] = m
			r.Total.add(t)
			models[t.Model] = true
			w, tok := turnWeight(t), turnTokens(t)
			if t.Cause != "" {
				retry.add(t.Cause, 1, tok, w)
				cls[0].turns++
				cls[0].tokens += tok
				cls[0].w += w
			}
			if t.Idle {
				idle.add(sess+" "+projectName(s.Project), 1, tok, w)
				cls[1].turns++
				cls[1].tokens += tok
				cls[1].w += w
			}
			if i == 0 && s.AgentID != "" {
				first := t.In + t.CW5 + t.CW1
				fw := float64(t.In)*WIn + float64(t.CW5)*WCW5 + float64(t.CW1)*WCW1
				name := s.Kind
				if name == "" {
					name = "(unknown type)"
				}
				fixed.add(name, 1, first, fw)
				cls[2].turns++
				cls[2].tokens += first
				cls[2].w += fw
				r.Agents++
			}
			if t.Carried > 0 {
				cls[3].tokens += t.Carried
				cls[3].w += float64(t.Carried) * WCR
			}
			if ctx := t.Ctx(); ctx > Big {
				c.Over150++
				big.add(sess+" "+projectName(s.Project), 1, tok, w)
				cls[4].turns++
				cls[4].tokens += tok
				cls[4].w += w
				if ctx > Huge {
					c.Over250++
					huge.add(sess+" "+projectName(s.Project), 1, tok, w)
					cls[5].turns++
					cls[5].tokens += tok
					cls[5].w += w
				}
			}
		}
		for _, j := range s.Injects {
			if !in(j.T) {
				continue
			}
			tok := j.Bytes / BytesPerToken
			inject.add(j.Hook, 1, tok, float64(tok)*WCW1)
			cls[3].turns++
			cls[3].tokens += tok
			cls[3].w += float64(tok) * WCW1
		}
		r.Miss.foldMiss(s.Turns, in)
		if c.Turns == 0 {
			continue
		}
		for m := range models {
			c.Models = append(c.Models, m)
		}
		sort.Strings(c.Models)
		r.Consumers = append(r.Consumers, c)
	}
	sort.SliceStable(r.Consumers, func(i, j int) bool {
		a, b := r.Consumers[i].Weighted(), r.Consumers[j].Weighted()
		if a != b {
			return a > b
		}
		return r.Consumers[i].Session+r.Consumers[i].AgentID < r.Consumers[j].Session+r.Consumers[j].AgentID
	})
	r.Miss.finish()
	tw := r.Total.Weighted()
	r.Classes = []Class{
		finishClass(ClassRetry, cls[0].turns, cls[0].tokens, cls[0].w, retry, tw),
		finishClass(ClassIdle, cls[1].turns, cls[1].tokens, cls[1].w, idle, tw),
		finishClass(ClassFixed, cls[2].turns, cls[2].tokens, cls[2].w, fixed, tw),
		finishClass(ClassInject, cls[3].turns, cls[3].tokens, cls[3].w, inject, tw),
		finishClass(ClassBig, cls[4].turns, cls[4].tokens, cls[4].w, big, tw),
		finishClass(ClassHuge, cls[5].turns, cls[5].tokens, cls[5].w, huge, tw),
	}
	return r
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// projectName is a project directory's last words: Claude Code names it after the
// working directory with the separators turned to dashes.
func projectName(p string) string {
	if p == "" {
		return unknownSession
	}
	const marker = "localhost"
	if i := strings.LastIndex(p, marker); i >= 0 {
		rest := strings.TrimPrefix(p[i+len(marker):], "-")
		if rest == "" {
			return "(localhost)"
		}
		return rest
	}
	return trunc(p, 24)
}

// Num writes a token count as 1.2k, 3.4M or 5.6G.
func Num(n int64) string {
	f := float64(n)
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.2fG", f/1e9)
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", f/1e6)
	case n >= 10_000:
		return fmt.Sprintf("%.0fk", f/1e3)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", f/1e3)
	}
	return fmt.Sprintf("%d", n)
}

func pct(a, b int64) float64 {
	if b == 0 {
		return 0
	}
	return 100 * float64(a) / float64(b)
}

// Render writes the report as text: the totals by model, the top consumers, the
// classes of waste with one summary line each.
func Render(w io.Writer, r *Report, top int) {
	tot := r.Total
	fmt.Fprintf(w, "agentscope burn  %s .. %s  (%s)\n", r.From.Format("2006-01-02 15:04"), r.To.Format("2006-01-02 15:04 MST"), r.To.Sub(r.From).Round(time.Minute))
	fmt.Fprintf(w, "read %d transcripts (%d from cache, %d unreadable); %d turns, %d sub-agents started, %d task notifications\n",
		r.Stats.Files, r.Stats.Cached, r.Stats.Unreadable, tot.Turns, r.Agents, r.Wakes)
	fmt.Fprintf(w, "weights (input-equivalents): input 1, cache write 5m 1.25, 1h 2, cache read 0.1, output 5\n\n")
	fmt.Fprintf(w, "%-34s %7s %8s %8s %8s %8s %8s %9s\n", "BY MODEL", "turns", "input", "cw 5m", "cw 1h", "c.read", "output", "weighted")
	models := make([]string, 0, len(r.ByModel))
	for m := range r.ByModel {
		models = append(models, m)
	}
	sort.Slice(models, func(i, j int) bool {
		a, b := r.ByModel[models[i]].Weighted(), r.ByModel[models[j]].Weighted()
		if a != b {
			return a > b
		}
		return models[i] < models[j]
	})
	row := func(name string, t Tally) {
		fmt.Fprintf(w, "%-34s %7d %8s %8s %8s %8s %8s %9s\n", trunc(name, 34), t.Turns, Num(t.In), Num(t.CW5), Num(t.CW1), Num(t.CR), Num(t.Out), Num(int64(t.Weighted())))
	}
	for _, m := range models {
		row(m, r.ByModel[m])
	}
	row("TOTAL", tot)
	n := min(top, len(r.Consumers))
	fmt.Fprintf(w, "\n%-62s %6s %8s %8s %8s %8s %8s %9s %5s %5s\n", fmt.Sprintf("TOP %d CONSUMERS", n), "turns", "input", "cache wr", "c.read", "output", "weighted", "share", ">150k", ">250k")
	for _, c := range r.Consumers[:n] {
		fmt.Fprintf(w, "%-62s %6d %8s %8s %8s %8s %9s %4.1f%% %4.0f%% %4.0f%%\n", trunc(c.Label(), 62), c.Turns, Num(c.In), Num(c.CW5+c.CW1), Num(c.CR), Num(c.Out),
			Num(int64(c.Weighted())), pctF(c.Weighted(), tot.Weighted()), pct(c.Over150, c.Turns), pct(c.Over250, c.Turns))
	}
	fmt.Fprintf(w, "\n%-40s %7s %9s %9s %6s  %s\n", "WASTE CLASSES (overlap)", "turns", "tokens", "weighted", "%tot", "top offender")
	for _, c := range r.Classes {
		fmt.Fprintf(w, "%-40s %7d %9s %9s %5.1f%%  %s\n", c.Name, c.Turns, Num(c.Tokens), Num(int64(c.Weighted)), c.Pct, c.Top)
	}
	for _, c := range r.Classes {
		if c.Name != ClassRetry || len(c.Parts) == 0 {
			continue
		}
		fmt.Fprintf(w, "\nretries by gate:\n")
		for _, p := range c.Parts {
			fmt.Fprintf(w, "  %-22s %6d turns %9s tokens %9s weighted\n", p.Name, p.Turns, Num(p.Tokens), Num(int64(p.Weighted)))
		}
	}
	fmt.Fprintf(w, "\ncontext: %.1f%% of turns above 150k, %.1f%% above 250k\n", pct(r.Classes[4].Turns, tot.Turns), pct(r.Classes[5].Turns, tot.Turns))
	renderMiss(w, r.Miss)
}

// renderMiss writes the cache-miss section: misses by gap and lifetime, then the
// 1 hour verdict.
func renderMiss(w io.Writer, m CacheMiss) {
	fmt.Fprintf(w, "\n%-14s %7s %9s %9s %9s   (cache miss: writes >= %.0f%% of the prompt, >= %s)\n", "CACHE MISS", "turns", "cw 5m", "cw 1h", "weighted", 100*MissShare, Num(MissMin))
	for _, b := range m.Buckets {
		fmt.Fprintf(w, "%-14s %7d %9s %9s %9s\n", b.Gap, b.Turns, Num(b.CW5), Num(b.CW1), Num(int64(b.Weighted)))
	}
	fmt.Fprintf(w, "1h writes %s tokens = %s weighted (premium over 5m %s); gaps 5-60 min: %d turns read %s tokens, %s as rewrites under 5m vs %s read\n",
		Num(m.CW1), Num(int64(m.CW1Weighted)), Num(int64(m.Premium)), m.MidTurns, Num(m.MidRead), Num(int64(m.Rewrite)), Num(int64(m.Actual)))
	fmt.Fprintf(w, "%s\n", m.Verdict())
}

func pctF(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return 100 * a / b
}
