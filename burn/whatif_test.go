package burn

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func always(int64) bool { return true }

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

// noPanic turns a crash of f into a failure that says what was expected.
func noPanic(t *testing.T, what string, f func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("%s: %v", what, r)
		}
	}()
	f()
}

// TestNothingToReplay stays first: a later test would crash the binary before this
// one could say what is wrong.
func TestNothingToReplay(t *testing.T) {
	noPanic(t, "no turns save nothing", func() {
		if s, n := Restart(nil, Policy{Turns: 1}, 0, always); s != 0 || n != 0 {
			t.Errorf("no turns: %v, %d", s, n)
		}
	})
	noPanic(t, "the median of nothing is 0", func() {
		if m := median(nil); m != 0 {
			t.Errorf("median of nothing: %d", m)
		}
	})
	if m := median([]int64{9, 1, 5}); m != 5 {
		t.Errorf("median: %d", m)
	}
}

func TestPipelineShape(t *testing.T) {
	for cmd, want := range map[string]string{
		`go test ./... 2>&1 | tail -3`:           ShapeSimple,
		`cat a.txt | head -n 20`:                 ShapeSimple,
		`cat a.txt | head`:                       ShapeSimple,
		`git log --format="%h | %s" | head -5`:   ShapeSimple,
		`echo a\|b | tail -1`:                    ShapeSimple,
		`cd x && go vet ./... 2>&1 | tail -5`:    ShapeChain,
		"cat a | head -5; cat b | head -5":       ShapeChain,
		"cat a | head -5\ncat b":                 ShapeChain,
		`cat a | grep x`:                         ShapeOther,
		`cat a | grep x | head -3`:               ShapeOther,
		`cat a | tail -f`:                        ShapeOther,
		`cat a | head -5 > b`:                    ShapeOther,
		`echo "$(cat a | wc -l)" | head -1`:      ShapeOther,
		`echo "unclosed | head -1`:               ShapeOther,
		`sleep 1 & cat a | head -1`:              ShapeOther,
		`for f in a b; do (cat $f | head); done`: ShapeOther,
	} {
		if got := PipelineShape(cmd); got != want {
			t.Errorf("PipelineShape(%q) = %q, want %q", cmd, got, want)
		}
	}
}

func TestLighter(t *testing.T) {
	hit := Turn{CR: 100, CW1: 10}
	miss := Turn{CR: 20, CW1: 90}
	for _, c := range []struct {
		name string
		t    Turn
		n    int64
		want float64
	}{
		{"hit: reads go", hit, 50, 50 * WCR},
		{"miss: writes go, the base stays read", miss, 50, 50 * WCW1},
		{"more than there is", hit, 1000, 100*WCR + 10*WCW1},
		{"heavier", hit, -50, -50 * WCR},
	} {
		if got := lighter(c.t, c.n, 20); !near(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// TestLighterNegativeCostsReads tries every small turn: a context that is heavier by
// -n tokens costs exactly -n reads, whatever the turn read, wrote or was sent.
func TestLighterNegativeCostsReads(t *testing.T) {
	counts := []int64{0, 1, 2, 7}
	for _, cr := range counts {
		for _, cw1 := range counts {
			for _, cw5 := range counts {
				for _, in := range counts {
					for _, base := range counts {
						for _, n := range []int64{-1, -2, -7, -1 << 40, math.MinInt64} {
							turn := Turn{CR: cr, CW1: cw1, CW5: cw5, In: in}
							if got, want := lighter(turn, n, base), float64(n)*WCR; got != want {
								t.Fatalf("lighter(%+v, %d, %d) = %v, want %v", turn, n, base, got, want)
							}
						}
					}
				}
			}
		}
	}
}

// grow is a transcript of n turns whose context starts at 10k and grows by step.
func grow(n int, step int64) []TraceTurn {
	out := []TraceTurn{{Turn: Turn{T: 1, CW1: 10_000}}}
	for i := 1; i < n; i++ {
		out = append(out, TraceTurn{Turn: Turn{T: int64(i + 1), CR: out[i-1].Ctx(), CW1: step}})
	}
	return out
}

func TestRestart(t *testing.T) {
	turns := grow(1001, 100) // up to 110k
	if s, n := Restart(turns, Policy{Turns: 5000}, 5000, always); s != 0 || n != 0 {
		t.Fatalf("a policy never met changes nothing: %v, %d", s, n)
	}
	s, n := Restart(turns, Policy{Turns: 500}, 5000, always)
	if n != 2 || s <= 0 {
		t.Fatalf("two restarts of a transcript that only grows save: %v, %d", s, n)
	}
	if dear, _ := Restart(turns, Policy{Turns: 500}, 20_000, always); dear >= s {
		t.Fatalf("reading back more saves less: %v >= %v", dear, s)
	}
	// Over 60k near turn 502; from 17k, over it again some 430 turns later.
	if s, n := Restart(turns, Policy{Ctx: 60_000}, 5000, always); n != 2 || s <= 0 {
		t.Fatalf("over 60k twice: %v, %d", s, n)
	}
	// Restarting at the last turn pays the restart and gains one turn.
	if s, n := Restart(turns[:501], Policy{Turns: 500}, 5000, always); n != 1 || s >= 0 {
		t.Fatalf("a restart with nothing after it loses: %v, %d", s, n)
	}
	if s, n := Restart(turns, Policy{Turns: 500}, 5000, func(int64) bool { return false }); s != 0 || n != 0 {
		t.Fatalf("outside the window: %v, %d", s, n)
	}
}

func TestRestartExactCost(t *testing.T) {
	turns := grow(3, 50_000) // 10k, 60k, 110k
	s, n := Restart(turns, Policy{Ctx: 50_000}, 4_000, always)
	// Before the third turn: 60k becomes 10k base + 4k reread + 2k note = 16k, then +50k.
	want := 44_000*WCR - (60_000*WCR + 2_000*WOut) - (10_000*WCW1 + 6_000*WCW1) - 2*(12_000*WCR+300*WOut)
	if n != 1 || !near(s, want) {
		t.Fatalf("%v (%d), want %v", s, n, want)
	}
}

func TestRestartFollowsARealCompaction(t *testing.T) {
	turns := append(grow(3, 50_000), TraceTurn{Turn: Turn{T: 9, CR: 12_000}})
	s, _ := Restart(turns, Policy{Ctx: 50_000}, 4_000, always)
	before, _ := Restart(turns[:3], Policy{Ctx: 50_000}, 4_000, always)
	if d := s - before; d > 0 {
		t.Fatalf("nothing is left to save on a turn that was really compacted: %v", d)
	}
}

func TestRestartThatDoesNotHalveTheContextIsNotMade(t *testing.T) {
	if s, n := Restart(grow(1001, 100), Policy{Ctx: 60_000}, 40_000, always); n != 1 {
		t.Fatalf("52k fresh is worth it once, near 104k: %v, %d", s, n)
	}
	if s, n := Restart(grow(601, 100), Policy{Ctx: 60_000}, 40_000, always); n != 0 || s != 0 {
		t.Fatalf("52k fresh is no restart at 60k: %v, %d", s, n)
	}
}

func TestCompactions(t *testing.T) {
	life := grow(101, 1000)                                          // 10k to 110k
	for i, ctx := 0, int64(30_000); i < 40; i, ctx = i+1, ctx+2000 { // then from 30k, twice as fast
		life = append(life, TraceTurn{Turn: Turn{T: 200, CR: ctx}})
	}
	short := append(grow(101, 1000), TraceTurn{Turn: Turn{T: 200, CR: 20_000}})
	got := compactions([]Trace{{Agent: true, Turns: life}, {Turns: short}, {}}, always)
	want := Compactions{N: 1, Agents: 1, Base: 10_000, Before: 110_000, After: 30_000, Growth: 40_000, Usual: 178_000 * 20 / 141}
	if got != want {
		t.Fatalf("%+v, want %+v", got, want)
	}
}

func TestToolCosts(t *testing.T) {
	turns := []TraceTurn{
		{Turn: Turn{CW1: 1000}},
		{Turn: Turn{CR: 1000, CW1: 200}, Results: []ToolOut{{"Bash", 400}, {"Read", 400}}}, // 100 tokens each
		{Turn: Turn{CR: 1200, CW1: 10}},
		{Turn: Turn{CR: 100}}, // compacted
		{Turn: Turn{CR: 100, CW5: 50}, Results: []ToolOut{{"Bash", 4000}}}, // 1000 estimated, 50 came
	}
	by := map[string]*ToolCost{}
	toolCosts(turns, by, always)
	b, r := by["Bash"], by["Read"]
	if b.Results != 2 || b.Tokens != 150 || !near(b.Written, 100*WCW1+50*WCW5) || !near(b.Reread, 100*WCR) {
		t.Errorf("Bash %+v", *b)
	}
	if r.Tokens != 100 || !near(r.Weighted(), 100*WCW1+100*WCR) {
		t.Errorf("Read %+v", *r)
	}
}

func call(id string, sec int, tool, toolID, command string) string {
	return asst(id, sec, 1, 0, 1000, 10_000, 10, fmt.Sprintf(`{"type":"tool_use","id":%q,"name":%q,"input":{"command":%q}}`, toolID, tool, command))
}

func answer(sec int, toolID string, isErr bool, text string) string {
	return fmt.Sprintf(`{"type":"user","timestamp":%q,"message":{"content":[{"type":"tool_result","tool_use_id":%q,"is_error":%v,"content":%q}]}}`, ts(sec), toolID, isErr, text)
}

func TestReplayFromDisk(t *testing.T) {
	root := t.TempDir()
	refused := "PreToolUse:Bash hook error: Refused: it does the work in the shell instead of invoking a tool: a pipeline."
	write(t, filepath.Join(root, "p", "s1.jsonl"),
		call("m1", 1, "Bash", "t1", "cat a | head -5"),
		answer(2, "t1", true, refused),
		call("m2", 3, "Bash", "t2", "brief -n 5 --head -- cat a"),
		answer(4, "t2", false, refused), // a file quoting the refusal is none
		call("m3", 5, "Read", "t3", ""),
		answer(6, "nobody", false, "x"),
		`{"type":"assistant","message":"not decodable" "type":"tool_use"`,
		`{"type":"user" "tool_result"`,
	)
	write(t, filepath.Join(root, "p", "s1", "subagents", "agent-a.jsonl"), call("a1", 1, "Bash", "t1", "ls"))
	traces, bad := LoadTraces(root, t0.Add(-time.Hour), 0)
	if len(traces) != 2 || bad != 0 {
		t.Fatalf("%d traces, %d unreadable", len(traces), bad)
	}
	w := Replay(traces, bad, t0, t0.Add(time.Minute))
	if w.Total.Turns != 4 || w.Pipes[0].Refused != 1 || w.Pipes[1].Refused+w.Pipes[2].Refused != 0 {
		t.Fatalf("%+v", w)
	}
	if want := 1 + 1000*WCW1 + 10_000*WCR + 10*WOut; !near(w.Pipes[0].Weighted, want) {
		t.Errorf("the retry turn weighs %v, want %v", w.Pipes[0].Weighted, want)
	}
	if len(w.Splits) != len(policies)*len(rereads) {
		t.Errorf("%d split rows", len(w.Splits))
	}
	var out bytes.Buffer
	RenderWhatIf(&out, w)
	for _, want := range []string{"2 transcripts (0 unreadable), 4 turns", "Bash", "38.4% removed", "every 500 turns", "context over 80k", ShapeSimple} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("lacks %q:\n%s", want, out.String())
		}
	}
	if none := Replay(traces, 0, t0.Add(time.Hour), t0.Add(2*time.Hour)); none.Total.Turns != 0 {
		t.Errorf("outside the window: %+v", none.Total)
	}
	RenderWhatIf(&out, Replay(nil, 0, t0, t0))
	if strings.Contains(out.String(), "NaN") {
		t.Error("an empty replay divides by zero")
	}
}

func TestReadTraceMissing(t *testing.T) {
	if _, err := ReadTrace(filepath.Join(t.TempDir(), "none.jsonl")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("want the error of the open: %v", err)
	}
}

// TestReplayIgnoresTurnsWithoutUsage: an API error is recorded as a turn of zero
// tokens. It is counted, as burn counts it, and changes nothing else.
func TestReplayIgnoresTurnsWithoutUsage(t *testing.T) {
	replay := func(turns []TraceTurn) *WhatIf {
		return Replay([]Trace{{Turns: turns}}, 0, time.Unix(0, 0), time.Unix(5000, 0))
	}
	first, second := ToolOut{"Bash", 400}, ToolOut{"Read", 80}

	clean := grow(1001, 100)
	clean[600].Results = []ToolOut{first, second}
	clean[600].Pipes = []string{ShapeSimple, ShapeChain}

	noisy := grow(1001, 100)
	noisy[600].Results = []ToolOut{second}
	noisy[600].Pipes = []string{ShapeChain}
	failed := TraceTurn{Turn: Turn{T: 600}, Results: []ToolOut{first}, Pipes: []string{ShapeSimple}}
	noisy = slices.Insert(noisy, 600, failed)
	noisy = slices.Insert(noisy, 0, TraceTurn{Turn: Turn{T: 1}})

	want, got := replay(clean), replay(noisy)
	if got.Total.Turns != want.Total.Turns+2 {
		t.Errorf("%d turns, want all %d counted", got.Total.Turns, want.Total.Turns+2)
	}
	if want.Compacted.N != 0 || want.Splits[0].Restarts == 0 {
		t.Fatalf("the reference must restart and never compact: %+v", want)
	}
	if !reflect.DeepEqual(got.Splits, want.Splits) {
		t.Errorf("restarts\n%+v, want\n%+v", got.Splits, want.Splits)
	}
	if got.Compacted != want.Compacted {
		t.Errorf("compactions %+v, want %+v", got.Compacted, want.Compacted)
	}
	if !reflect.DeepEqual(got.Tools, want.Tools) {
		t.Errorf("tools\n%+v, want\n%+v", got.Tools, want.Tools)
	}
	if !reflect.DeepEqual(got.Pipes, want.Pipes) {
		t.Errorf("pipes\n%+v, want\n%+v", got.Pipes, want.Pipes)
	}
	if noisy[0].Ctx() != 0 || len(noisy) != 1003 {
		t.Error("the caller's turns were changed")
	}
}

func TestReplayNegativeCounts(t *testing.T) {
	turns := append([]TraceTurn{{Turn: Turn{T: 1, In: -5}}}, grow(25, 100)...)
	noPanic(t, "a damaged transcript is replayed", func() {
		w := Replay([]Trace{{Turns: turns}}, 0, time.Unix(0, 0), time.Unix(99, 0))
		if w.Compacted.N != 0 {
			t.Errorf("a negative context is no compaction: %+v", w.Compacted)
		}
	})
	got := sent([]TraceTurn{{Turn: Turn{In: -1, CW5: -1, CW1: -1, CR: 7, Out: -1}}})
	if len(got) != 1 || got[0].Turn != (Turn{CR: 7}) {
		t.Errorf("negative counts are none: %+v", got)
	}
}

// TestRestartPaysTheLifetimeInUse is TestRestartExactCost for a transcript that writes
// its cache for 5 minutes.
func TestRestartPaysTheLifetimeInUse(t *testing.T) {
	turns := grow(3, 50_000)
	for i := range turns {
		turns[i].CW5, turns[i].CW1 = turns[i].CW1, 0
	}
	s, n := Restart(turns, Policy{Ctx: 50_000}, 4_000, always)
	want := 44_000*WCR - (60_000*WCR + 2_000*WOut) - (10_000*WCW5 + 6_000*WCW5) - 2*(12_000*WCR+300*WOut)
	if n != 1 || !near(s, want) {
		t.Fatalf("%v (%d), want %v", s, n, want)
	}
}

func TestReplayToolsHeaviestFirst(t *testing.T) {
	trace := Trace{Turns: []TraceTurn{
		{Turn: Turn{T: 1, CW1: 10_000}},
		{Turn: Turn{T: 2, CR: 10_000, CW1: 2_000}, Results: []ToolOut{{"Mid", 4}, {"Zed", 4000}, {"Ant", 4}}},
	}}
	var got []string
	for _, c := range Replay([]Trace{trace}, 0, time.Unix(0, 0), time.Unix(9, 0)).Tools {
		got = append(got, c.Tool)
	}
	if want := []string{"Zed", "Ant", "Mid"}; !slices.Equal(got, want) {
		t.Fatalf("%v, want %v: heaviest first, then by name", got, want)
	}
}
