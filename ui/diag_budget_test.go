package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/go-agentsync/agentscope/model"
)

var diagNow = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

func budgetSnap(b *model.Budget) model.Snapshot {
	s := snapWith(nil)
	s.Budget = b
	return s
}

func healthyBudget() *model.Budget {
	return &model.Budget{
		At:   diagNow.Unix(),
		Cell: model.Cell{State: model.Measured},
		Rows: []model.BudgetRow{{Token: "ab12cd34", File: ".github-token", Resource: "core", Limit: 5000, Remaining: 4200,
			Reset: diagNow.Add(28 * time.Minute).Unix(), Observed: diagNow.Add(-40 * time.Second).Unix(), Source: "rate_limit"}},
		Spenders:          []model.BudgetSpender{{Session: "aaaaaaaa", Program: "prwait", Calls: 12, Units: 12}},
		Unattributed:      30,
		UnattributedKnown: true,
	}
}

func diagScene(t *testing.T, b *model.Budget) *Scene {
	t.Helper()
	s := newScene(t)
	s.VM().Apply(budgetSnap(b))
	s.VM().Tab.Set(TabDiagnostics)
	return s
}

func TestDiagnosticsTabShowsTheBudgetAndWhoSpentIt(t *testing.T) {
	s := diagScene(t, healthyBudget())
	if s.pages.Visible().Get() != "diagnostics" || s.PanelVisible() {
		t.Fatalf("page %q", s.pages.Visible().Get())
	}
	if len(s.bTable.Rows) != 1 || len(s.sTable.Rows) != 2 {
		t.Fatalf("%d budget rows, %d spenders", len(s.bTable.Rows), len(s.sTable.Rows))
	}
	got := strings.Join(s.bTable.Rows[0], "|")
	for _, want := range []string{"ab12cd34 (.github-token)", "core", "4200 / 5000 (84 %)", "(in 29 min)", "rate_limit"} {
		if !strings.Contains(got, want) {
			t.Errorf("row %q lacks %q", got, want)
		}
	}
	if un := s.sTable.Rows[1]; un[1] != "unattributed" || un[3] != "30" {
		t.Fatalf("unattributed row = %v", un)
	}
	pixels(s)
	s.VM().Dark.Set(true)
	pixels(s)
}

func TestUnmeasuredBudgetIsNeverZeroNorGreen(t *testing.T) {
	b := &model.Budget{At: diagNow.Unix(), Cell: model.Cell{State: model.NotMeasured, Reason: "no readable token file; ledger empty"}}
	s := diagScene(t, b)
	d := s.VM().Diag
	if d.BudgetRows.Len() != 0 {
		t.Fatalf("%d budget rows for a view that measured nothing", d.BudgetRows.Len())
	}
	if n := d.BudgetNote.Get(); n != "not measured: no readable token file; ledger empty" {
		t.Fatalf("note = %q", n)
	}
	if d.Spenders.Len() != 1 || d.Spenders.At(0).Units != "not measured" {
		t.Fatalf("spenders = %+v: unattributed must read not measured, never 0", d.Spenders)
	}
	// A row with no limit is not green either.
	l := budgetLine(model.BudgetRow{Token: "x", Resource: "core"}, diagNow)
	if l.Level != model.LevelGrey || l.Left != "not measured" {
		t.Fatalf("line = %+v", l)
	}
	if _, ok := levelBand(model.LevelGrey); ok {
		t.Fatal("grey has a colour")
	}
	pixels(s)
}

func TestBudgetRowsGoRedBelowTenPercentAndOnSecondary(t *testing.T) {
	b := healthyBudget()
	b.Rows[0].Remaining = 400
	if l := budgetLine(b.Rows[0], diagNow); l.Level != model.LevelRed {
		t.Fatalf("level = %v", l.Level)
	}
	b.Rows[0].Remaining = 4000
	b.Rows[0].Secondary = diagNow.Add(-2 * time.Minute).Unix()
	l := budgetLine(b.Rows[0], diagNow)
	if l.Level != model.LevelRed || !strings.Contains(l.Left, "secondary limit") {
		t.Fatalf("line = %+v", l)
	}
	band, ok := levelBand(l.Level)
	if !ok || band != model.Bands-1 {
		t.Fatalf("band %d %v", band, ok)
	}
	for lv, want := range map[model.Level]int{model.LevelGreen: model.BandCalm, model.LevelAmber: model.BandWarm} {
		if got, ok := levelBand(lv); !ok || got != want {
			t.Fatalf("level %v -> band %d", lv, got)
		}
	}
}

func TestPartialBudgetIsSaidAndResetPastIsSaid(t *testing.T) {
	b := healthyBudget()
	b.Cell = model.Cell{State: model.Partial, Reason: "/rate_limit unreadable"}
	b.Rows[0].Reset = diagNow.Add(-time.Minute).Unix()
	s := diagScene(t, b)
	if n := s.VM().Diag.BudgetNote.Get(); n != "partly measured: /rate_limit unreadable" {
		t.Fatalf("note = %q", n)
	}
	if r := s.VM().Diag.BudgetRows.At(0).Reset; !strings.Contains(r, "(past)") {
		t.Fatalf("reset = %q", r)
	}
}

func TestBudgetFollowsTheLanguageAndAbsentDataReads(t *testing.T) {
	s := diagScene(t, nil)
	d := s.VM().Diag
	if d.BudgetNote.Get() != "reading the call ledger..." || d.BudgetRows.Len() != 0 {
		t.Fatalf("note %q", d.BudgetNote.Get())
	}
	s.VM().Apply(budgetSnap(healthyBudget()))
	s.VM().Prefs.LangSel.Set(2) // French
	defer s.VM().Prefs.LangSel.Set(1)
	if !strings.Contains(d.BudgetRows.At(0).Reset, "dans") || d.BudgetNote.Get() == "" {
		t.Fatalf("reset %q", d.BudgetRows.At(0).Reset)
	}
}
