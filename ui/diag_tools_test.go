package ui

import (
	"strings"
	"testing"

	"github.com/go-agentsync/agentscope/model"
)

func toolScene(t *testing.T, v *model.Tools) *Scene {
	t.Helper()
	s := newScene(t)
	snap := snapWith(nil)
	snap.Tools = v
	s.VM().Apply(snap)
	s.VM().Tab.Set(TabDiagnostics)
	return s
}

func troubledTools() *model.Tools {
	return &model.Tools{
		At: diagNow.Unix(), Cell: model.Cell{State: model.Measured}, Dir: "~/.local/bin", Want: "go1.27.4",
		Verified: 198, Unverified: 1, NoSum: 7, ToolchainBehind: 1, ReleaseBehind: 1, ReleaseUnread: 2,
		Rows: []model.ToolRow{
			{Name: "measure", Sum: model.SumUnverified, Why: "1 module(s) not confirmed", GoVersion: "go1.27.4", Release: model.RelCurrent},
			{Name: "deadcode", Sum: model.SumVerified, GoVersion: "go1.26.2", ReadsSource: true, ToolchainBehind: true, Release: model.RelCurrent},
			{Name: "ghnew", Sum: model.SumVerified, GoVersion: "go1.27.4", Release: model.RelBehind, Installed: "v0.11.0", Latest: "v0.13.2", Behind: 3},
			{Name: "fontcmp", Sum: model.SumNoSum, GoVersion: "go1.27.4", Release: model.RelBuiltLocally},
		},
	}
}

func TestToolsPaneBeforeTheFirstPassIsNotMeasuredNeverNone(t *testing.T) {
	s := toolScene(t, nil)
	d := s.VM().Diag
	if d.ToolRows.Len() != 0 || !strings.Contains(d.ToolNote.Get(), "not measured") {
		t.Fatalf("rows %d note %q", d.ToolRows.Len(), d.ToolNote.Get())
	}
	if strings.Contains(strings.ToLower(d.ToolNote.Get()), "none") {
		t.Errorf("the note says none: %q", d.ToolNote.Get())
	}
	pixels(s)
}

func TestToolsPaneShowsTheRowsTheirColoursAndTheCounts(t *testing.T) {
	s := toolScene(t, troubledTools())
	d := s.VM().Diag
	if len(s.tTable.Rows) != 4 {
		t.Fatalf("%d rows", len(s.tTable.Rows))
	}
	r := s.tTable.Rows
	if r[0][TColTool] != "measure" || r[0][TColSum] != "UNVERIFIED" || r[1][TColToolchain] != "go1.26.2 (older)" ||
		r[2][TColRelease] != "behind 3 (v0.11.0, latest v0.13.2)" || r[3][TColRelease] != "built locally" {
		t.Errorf("rows %v", r)
	}
	for i, want := range []model.Level{model.LevelRed, model.LevelAmber, model.LevelAmber, model.LevelAmber} {
		if got := d.ToolRows.At(i).Level; got != want {
			t.Errorf("row %d is %v, want %v", i, got, want)
		}
	}
	note := d.ToolNote.Get()
	for _, want := range []string{"~/.local/bin", "206 tools", "198 verified", "1 unverified", "7 with no sum", "older than go1.27.4", "1 behind", "2 whose release"} {
		if !strings.Contains(note, want) {
			t.Errorf("note %q lacks %q", note, want)
		}
	}
	pixels(s)
}

func TestToolsNoteOfACleanMachineHasNoOptionalClauses(t *testing.T) {
	note := toolNote(&model.Tools{Cell: model.Cell{State: model.Measured}, Dir: "~/bin", Verified: 3})
	if strings.Contains(note, "older than") || strings.Contains(note, "latest release") || !strings.Contains(note, "3 tools, 3 verified, 0 mismatch, 0 unverified, 0 with no sum") {
		t.Errorf("%q", note)
	}
}

func TestToolsNotMeasuredSaysWhy(t *testing.T) {
	s := toolScene(t, &model.Tools{At: diagNow.Unix(), Cell: model.Cell{State: model.NotMeasured, Reason: "permission denied"}})
	if s.VM().Diag.ToolRows.Len() != 0 || s.VM().Diag.ToolNote.Get() != "not measured: permission denied" {
		t.Fatalf("note %q", s.VM().Diag.ToolNote.Get())
	}
}

func TestToolsCellFillColoursOnlyTheChecksumOfAnExistingRow(t *testing.T) {
	s := toolScene(t, troubledTools())
	fill := s.tTable.CellFill
	for row := 0; row < 4; row++ {
		if _, ok := fill(row, TColSum); !ok {
			t.Fatalf("row %d has no colour", row)
		}
	}
	for _, rc := range [][2]int{{0, TColTool}, {0, TColWhy}, {-1, TColSum}, {4, TColSum}} {
		if _, ok := fill(rc[0], rc[1]); ok {
			t.Fatalf("cell %v is coloured", rc)
		}
	}
	red, _ := fill(0, TColSum)
	amber, _ := fill(3, TColSum)
	if red == amber {
		t.Error("red and amber are the same colour")
	}
	s.VM().Diag.ToolRows.Append(ToolLine{Tool: "z", Level: model.LevelGrey})
	if _, ok := fill(4, TColSum); ok {
		t.Fatal("a grey row is coloured")
	}
}

func TestToolsFollowTheLanguage(t *testing.T) {
	s := toolScene(t, troubledTools())
	d := s.VM().Diag
	s.VM().Prefs.LangSel.Set(2) // French
	defer s.VM().Prefs.LangSel.Set(1)
	if !strings.Contains(d.ToolNote.Get(), "sans somme") || ToolTitles()[1] != "Somme" {
		t.Fatalf("note %q", d.ToolNote.Get())
	}
	if got := d.ToolRows.At(1).Toolchain; got != "go1.26.2 (ancien)" {
		t.Errorf("toolchain %q", got)
	}
}
