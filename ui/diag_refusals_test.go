package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/go-agentsync/agentscope/model"
)

func refusalScene(t *testing.T, r *model.Refusals) *Scene {
	t.Helper()
	s := newScene(t)
	snap := snapWith(nil)
	snap.Refusals = r
	s.VM().Apply(snap)
	s.VM().Tab.Set(TabDiagnostics)
	return s
}

func burstRefusals() *model.Refusals {
	return &model.Refusals{
		At:    diagNow.Unix(),
		Cell:  model.Cell{State: model.Measured},
		Check: model.RefusalCheck{Transcript: 3, Log: 3, State: model.LogOK},
		Rows: []model.RefusalRow{
			{Session: "aaaaaaaa-1111", Gate: "replystamp", Count: 3, Last: diagNow.Add(-2 * time.Minute).Unix(), Why: model.RefusalBurst,
				Excerpts: []model.RefusalExcerpt{{At: diagNow.Add(-2 * time.Minute).Unix(), Gate: "replystamp", Text: "no timestamp"}}},
			{Session: "bbbbbbbb-2222", Gate: "guard-bash", Count: 1, Last: diagNow.Add(-9 * time.Minute).Unix(), Why: model.RefusalStuck},
			{Session: "cccccccc-3333", Gate: "x", Count: 1, Last: diagNow.Unix()},
		},
	}
}

func TestRefusalPaneShowsRowsAndTheAlarmInWords(t *testing.T) {
	s := refusalScene(t, burstRefusals())
	if len(s.rTable.Rows) != 3 {
		t.Fatalf("%d rows", len(s.rTable.Rows))
	}
	got := strings.Join(s.rTable.Rows[0], "|")
	for _, want := range []string{"aaaaaaaa", "replystamp", "3", "2m", "burst"} {
		if !strings.Contains(got, want) {
			t.Errorf("row %q lacks %q", got, want)
		}
	}
	if !strings.Contains(strings.Join(s.rTable.Rows[1], "|"), "stuck") || s.rTable.Rows[2][RColWhy] != "-" {
		t.Fatalf("rows %v", s.rTable.Rows)
	}
	if n := s.VM().Diag.RefusalNote.Get(); !strings.Contains(n, "is red") {
		t.Fatalf("note = %q", n)
	}
	pixels(s)
	s.VM().Dark.Set(true)
	pixels(s)
}

func TestRefusalAlarmCellIsRedOnlyForAnAlarmedRow(t *testing.T) {
	s := refusalScene(t, burstRefusals())
	fill := s.rTable.CellFill
	if c, ok := fill(0, RColWhy); !ok || c != PressureColor(model.Bands-1, false) {
		t.Fatalf("burst fill = %v %v", c, ok)
	}
	if c, ok := fill(2, RColWhy); !ok || c != PressureColor(model.BandCalm, false) {
		t.Fatalf("calm fill = %v %v", c, ok)
	}
	for _, rc := range [][2]int{{0, RColGate}, {0, RColWhy + 1}, {-1, RColWhy}, {3, RColWhy}} {
		if _, ok := fill(rc[0], rc[1]); ok {
			t.Fatalf("cell %v is coloured", rc)
		}
	}
	s.VM().Diag.RefusalRows.Append(RefusalLine{Gate: "z", Level: model.LevelGrey})
	if _, ok := fill(3, RColWhy); ok {
		t.Fatal("a grey row is coloured")
	}
}

func TestRefusalNoteSaysEveryStateInWords(t *testing.T) {
	ok := model.Cell{State: model.Measured}
	for name, c := range map[string]struct {
		r    *model.Refusals
		want string
	}{
		"absent":     {nil, "reading the transcripts..."},
		"unmeasured": {&model.Refusals{Cell: model.Cell{State: model.NotMeasured, Reason: "first pass not ended"}}, "not measured: first pass not ended"},
		"partial":    {&model.Refusals{Cell: model.Cell{State: model.Partial, Reason: "1 transcript unreadable"}}, "partly measured: 1 transcript unreadable"},
		"empty":      {&model.Refusals{Cell: ok}, "no gate refused anything in the last 2 hours"},
		"disagree": {&model.Refusals{Cell: ok, Check: model.RefusalCheck{Transcript: 4, Log: 2, State: model.LogOK}},
			"no gate refused anything in the last 2 hours; replystamp: 4 in the transcripts, 2 in its denial log"},
		"agree": {&model.Refusals{Cell: ok, Check: model.RefusalCheck{Transcript: 2, Log: 2, State: model.LogOK}}, "no gate refused anything in the last 2 hours"},
	} {
		if got := refusalNote(c.r); got != c.want {
			t.Errorf("%s: note %q, want %q", name, got, c.want)
		}
	}
}

func TestUnmeasuredRefusalsShowNoRowsAndNothingGreen(t *testing.T) {
	s := refusalScene(t, &model.Refusals{At: diagNow.Unix(), Cell: model.Cell{State: model.NotMeasured, Reason: "boom"}})
	d := s.VM().Diag
	if d.RefusalRows.Len() != 0 || d.RefusalNote.Get() != "not measured: boom" {
		t.Fatalf("rows %d note %q", d.RefusalRows.Len(), d.RefusalNote.Get())
	}
	pixels(s)
}

func TestSelectingARefusalRowReadsTheGatesWords(t *testing.T) {
	s := refusalScene(t, burstRefusals())
	d := s.VM().Diag
	if d.RefDetail.Len() != 1 || !strings.Contains(d.RefDetail.At(0), "Select a row") {
		t.Fatalf("no selection: %v", d.RefDetail.Len())
	}
	d.RefSel.Set(0)
	if d.RefDetail.Len() != 2 || !strings.Contains(d.RefDetail.At(0), "aaaaaaaa") || !strings.Contains(d.RefDetail.At(1), "replystamp: no timestamp") {
		t.Fatalf("detail %v %q", d.RefDetail.Len(), d.RefDetail.At(1))
	}
	d.RefSel.Set(1) // a row that kept no words
	if d.RefDetail.Len() != 2 || d.RefDetail.At(1) != "(no words kept)" {
		t.Fatalf("empty detail %v", d.RefDetail.Len())
	}
	d.RefSel.Set(9) // past the end
	if d.RefDetail.Len() != 1 {
		t.Fatalf("out of range detail %v", d.RefDetail.Len())
	}
	pixels(s)
}

func TestRefusalsFollowTheLanguage(t *testing.T) {
	s := refusalScene(t, burstRefusals())
	d := s.VM().Diag
	s.VM().Prefs.LangSel.Set(2) // French
	defer s.VM().Prefs.LangSel.Set(1)
	if !strings.Contains(d.RefusalNote.Get(), "transcriptions") || RefusalTitles()[1] != "Porte" || !strings.Contains(d.RefusalRows.At(0).Why, "rafale") {
		t.Fatalf("note %q", d.RefusalNote.Get())
	}
}
