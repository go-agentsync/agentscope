package ui

import (
	"strings"
	"testing"

	"github.com/go-agentsync/agentscope/model"
)

func bgScene(t *testing.T, v *model.Background) *Scene {
	t.Helper()
	s := newScene(t)
	snap := snapWith(nil)
	snap.Background = v
	s.VM().Apply(snap)
	s.VM().Tab.Set(TabDiagnostics)
	return s
}

func troubledBackground() *model.Background {
	at := diagNow.Unix()
	return &model.Background{
		At: at, Cell: model.Cell{State: model.Partial, Reason: "2 transcripts could not be read"},
		Running: 3, Waiting: 1, Unknown: 2, Orphaned: 1, Failed: 4, Finished: 20, Stopped: 5, Sessions: 6, Hidden: 9,
		Rows: []model.BgRow{
			{Session: "0123456789abcdef", ID: "a1", Kind: model.BgAgent, Title: "review it", State: model.BgFailed, Start: at - 7200, Last: at - 600, Why: model.BgQuota, Detail: "You've hit your limit"},
			{Session: "0123456789abcdef", ID: "b1", Kind: model.BgBash, Title: "prwait -repo o/r 12", Waits: "PR o/r#12", State: model.BgRunning, Start: at - 20000, Last: at - 60, Why: model.BgLong, Output: "tick 9"},
			{Session: "fedcba9876543210", ID: "b2", Kind: model.BgBash, State: model.BgUnknown, Start: at - 9000, Last: at - 8000},
			{Session: "fedcba9876543210", ID: "a2", Kind: model.BgAgent, Title: "x", State: model.BgWaiting, Start: at - 900, Last: at - 30},
		},
	}
}

func TestBackgroundPaneBeforeTheFirstPassIsNotMeasuredNeverNone(t *testing.T) {
	s := bgScene(t, nil)
	d := s.VM().Diag
	if d.BgRows.Len() != 0 || !strings.Contains(d.BgNote.Get(), "not measured") || strings.Contains(strings.ToLower(d.BgNote.Get()), "none") {
		t.Fatalf("rows %d note %q", d.BgRows.Len(), d.BgNote.Get())
	}
	pixels(s)
}

func TestBackgroundNotMeasuredSaysWhy(t *testing.T) {
	s := bgScene(t, &model.Background{At: diagNow.Unix(), Cell: model.Cell{State: model.NotMeasured, Reason: "the first pass has not ended"}})
	if s.VM().Diag.BgRows.Len() != 0 || s.VM().Diag.BgNote.Get() != "not measured: the first pass has not ended" {
		t.Fatalf("note %q", s.VM().Diag.BgNote.Get())
	}
}

func TestBackgroundPaneShowsTheRowsTheirColoursAndTheCounts(t *testing.T) {
	s := bgScene(t, troubledBackground())
	d := s.VM().Diag
	if len(s.bgTable.Rows) != 4 {
		t.Fatalf("%d rows", len(s.bgTable.Rows))
	}
	r := s.bgTable.Rows
	if r[0][BgColTask] != "review it" || r[0][BgColState] != "failed" || r[0][BgColKind] != "agent" || r[0][BgColSession] != model.ShortID("0123456789abcdef") ||
		!strings.HasPrefix(r[0][BgColWhy], "failed on a quota limit and nothing resumed it · You've hit your limit") {
		t.Errorf("row 0 %v", r[0])
	}
	if r[1][BgColState] != "running (inferred)" || r[1][BgColKind] != "shell" ||
		!strings.Contains(r[1][BgColWhy], "waits on PR o/r#12") || !strings.HasSuffix(r[1][BgColWhy], "tick 9") {
		t.Errorf("row 1 %v", r[1])
	}
	if r[2][BgColTask] != "b2" || r[2][BgColWhy] != "" { // no title: the id stands in
		t.Errorf("row 2 %v", r[2])
	}
	for i, want := range []model.Level{model.LevelRed, model.LevelRed, model.LevelAmber, model.LevelGreen} {
		if got := d.BgRows.At(i).Level; got != want {
			t.Errorf("row %d is %v, want %v", i, got, want)
		}
	}
	note := d.BgNote.Get()
	for _, want := range []string{"last 48 h", "3 running", "1 waiting", "2 unknown", "1 orphaned", "4 failed", "20 finished", "5 stopped", "6 sessions with an open task",
		"9 more not listed", "partial: 2 transcripts could not be read", "inferred"} {
		if !strings.Contains(note, want) {
			t.Errorf("note %q lacks %q", note, want)
		}
	}
	pixels(s)
}

func TestBackgroundNoteOfAQuietWorkspaceHasNoOptionalClauses(t *testing.T) {
	note := bgNote(&model.Background{Cell: model.Cell{State: model.Measured}})
	if strings.Contains(note, "not listed") || strings.Contains(note, "partial") || !strings.Contains(note, "0 running") {
		t.Errorf("%q", note)
	}
}

func TestBackgroundLongTextsAreCapped(t *testing.T) {
	l := bgLine(model.BgRow{Title: strings.Repeat("t", 200), Detail: strings.Repeat("d", 300), State: model.BgFailed, Kind: model.BgBash}, diagNow)
	if len([]rune(l.Task)) > 60 || len([]rune(l.Why)) > 160 {
		t.Fatalf("%d %d", len([]rune(l.Task)), len([]rune(l.Why)))
	}
}

func TestBackgroundCellFillColoursOnlyTheStateOfAnExistingRow(t *testing.T) {
	s := bgScene(t, troubledBackground())
	fill := s.bgTable.CellFill
	for row := 0; row < 4; row++ {
		if _, ok := fill(row, BgColState); !ok {
			t.Fatalf("row %d has no colour", row)
		}
	}
	for _, rc := range [][2]int{{0, BgColTask}, {0, BgColWhy}, {-1, BgColState}, {4, BgColState}} {
		if _, ok := fill(rc[0], rc[1]); ok {
			t.Fatalf("cell %v is coloured", rc)
		}
	}
	red, _ := fill(0, BgColState)
	amber, _ := fill(2, BgColState)
	if red == amber {
		t.Error("red and amber are the same colour")
	}
	s.VM().Diag.BgRows.Append(BgLine{Task: "z", Level: model.LevelGrey})
	if _, ok := fill(4, BgColState); ok {
		t.Fatal("a grey row is coloured")
	}
}

func TestBackgroundFollowsTheLanguage(t *testing.T) {
	s := bgScene(t, troubledBackground())
	d := s.VM().Diag
	s.VM().Prefs.LangSel.Set(2) // French
	defer s.VM().Prefs.LangSel.Set(1)
	if !strings.Contains(d.BgNote.Get(), "orphelines") || BgTitles()[1] != "État" {
		t.Fatalf("note %q", d.BgNote.Get())
	}
	if got := d.BgRows.At(0).State; got != "échouée" {
		t.Errorf("state %q", got)
	}
}
