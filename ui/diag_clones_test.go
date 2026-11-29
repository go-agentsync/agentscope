package ui

import (
	"strings"
	"testing"

	"github.com/go-agentsync/agentscope/model"
)

func cloneScene(t *testing.T, v *model.Clones) *Scene {
	t.Helper()
	s := newScene(t)
	snap := snapWith(nil)
	snap.Clones = v
	s.VM().Apply(snap)
	s.VM().Tab.Set(TabDiagnostics)
	return s
}

func troubledClones() *model.Clones {
	return &model.Clones{
		At: diagNow.Unix(), Cell: model.Cell{State: model.Partial, Reason: "some repositories could not be read"},
		Root: "~/work", Total: 300, Current: 280, Dirty: 9, Behind: 6, Stale: 3, Unknown: 1, Orphan: 1, Worktree: 12,
		Ahead: 2, NoUpstream: 4, Credentials: 1, TimedOut: 2, Hidden: 5,
		Rows: []model.CloneRow{
			{Path: "svc/api", Kind: "clone", Branch: "fix", Verdict: model.CloneCurrent, Ahead: 2, Why: "level"},
			{Path: "svc/web", Kind: "clone", Branch: "main", Verdict: model.CloneBehind, Behind: 3, Ahead: 1, Why: "behind 3"},
			{Path: "old/wt", Kind: "worktree", Branch: "x", Verdict: model.CloneOrphan, Why: "its git dir is gone"},
			{Path: "tools/cli", Kind: "clone", Branch: "main", Verdict: model.CloneBehind, Behind: 4},
			{Path: "lib/x", Kind: "clone", Branch: "topic", Verdict: model.CloneDirty, Dirty: 2, Untracked: 1, NoUpstream: true},
			{Path: "lib/leaky", Kind: "clone", Branch: "main", Verdict: model.CloneCurrent, Credential: true},
			{Path: "lib/tracked", Kind: "clone", Branch: "wip", Verdict: model.CloneCurrent, NoUpstream: true},
		},
	}
}

func TestClonesPaneBeforeTheFirstPassIsNotMeasuredNeverNone(t *testing.T) {
	s := cloneScene(t, nil)
	d := s.VM().Diag
	if d.CloneRows.Len() != 0 || !strings.Contains(d.CloneNote.Get(), "not measured") {
		t.Fatalf("rows %d note %q", d.CloneRows.Len(), d.CloneNote.Get())
	}
	if strings.Contains(strings.ToLower(d.CloneNote.Get()), "none") {
		t.Errorf("the note says none: %q", d.CloneNote.Get())
	}
	pixels(s)
}

func TestClonesPaneShowsTheRowsTheirColoursAndTheCounts(t *testing.T) {
	s := cloneScene(t, troubledClones())
	d := s.VM().Diag
	if len(s.cTable.Rows) != 7 {
		t.Fatalf("%d rows", len(s.cTable.Rows))
	}
	r := s.cTable.Rows
	if r[0][CColClone] != "svc/api" || r[0][CColSync] != "ahead 2" || r[1][CColSync] != "ahead 1, behind 3" ||
		r[2][CColState] != "orphan-worktree (worktree)" || r[3][CColSync] != "behind 4" ||
		r[4][CColChanges] != "2 changed, 1 untracked" || r[4][CColSync] != "no upstream" ||
		!strings.HasPrefix(r[5][CColWhy], "the remote URL carries a credential") || r[6][CColChanges] != "" {
		t.Errorf("rows %v", r)
	}
	for i, want := range []model.Level{model.LevelRed, model.LevelRed, model.LevelRed, model.LevelAmber, model.LevelAmber, model.LevelRed, model.LevelAmber} {
		if got := d.CloneRows.At(i).Level; got != want {
			t.Errorf("row %d is %v, want %v", i, got, want)
		}
	}
	note := d.CloneNote.Get()
	for _, want := range []string{"~/work", "300 clones", "280 current", "9 dirty", "6 behind", "1 orphan", "2 with commits only here", "4 on a branch tracking nothing",
		"1 with a credential", "5 more not listed", "partial: 2 not read (some repositories could not be read)"} {
		if !strings.Contains(note, want) {
			t.Errorf("note %q lacks %q", note, want)
		}
	}
	pixels(s)
}

func TestClonesNoteOfACleanWorkspaceHasNoOptionalClauses(t *testing.T) {
	note := cloneNote(&model.Clones{Cell: model.Cell{State: model.Measured}, Root: "~/w", Total: 3, Current: 3})
	if strings.Contains(note, "not listed") || strings.Contains(note, "partial") || !strings.Contains(note, "3 clones, 3 current, 0 dirty") {
		t.Errorf("%q", note)
	}
}

func TestClonesNotMeasuredSaysWhy(t *testing.T) {
	s := cloneScene(t, &model.Clones{At: diagNow.Unix(), Cell: model.Cell{State: model.NotMeasured, Reason: "the clones could not be scanned: no root"}})
	if s.VM().Diag.CloneRows.Len() != 0 || s.VM().Diag.CloneNote.Get() != "not measured: the clones could not be scanned: no root" {
		t.Fatalf("note %q", s.VM().Diag.CloneNote.Get())
	}
}

func TestClonesCellFillColoursOnlyTheStateOfAnExistingRow(t *testing.T) {
	s := cloneScene(t, troubledClones())
	fill := s.cTable.CellFill
	for row := 0; row < 7; row++ {
		if _, ok := fill(row, CColState); !ok {
			t.Fatalf("row %d has no colour", row)
		}
	}
	for _, rc := range [][2]int{{0, CColClone}, {0, CColWhy}, {-1, CColState}, {7, CColState}} {
		if _, ok := fill(rc[0], rc[1]); ok {
			t.Fatalf("cell %v is coloured", rc)
		}
	}
	red, _ := fill(0, CColState)
	amber, _ := fill(3, CColState)
	if red == amber {
		t.Error("red and amber are the same colour")
	}
	s.VM().Diag.CloneRows.Append(CloneLine{Clone: "z", Level: model.LevelGrey})
	if _, ok := fill(7, CColState); ok {
		t.Fatal("a grey row is coloured")
	}
}

func TestClonesFollowTheLanguage(t *testing.T) {
	s := cloneScene(t, troubledClones())
	d := s.VM().Diag
	s.VM().Prefs.LangSel.Set(2) // French
	defer s.VM().Prefs.LangSel.Set(1)
	if !strings.Contains(d.CloneNote.Get(), "orphelins") || CloneTitles()[1] != "État" {
		t.Fatalf("note %q", d.CloneNote.Get())
	}
	if got := d.CloneRows.At(2).State; got != "orphan-worktree (arbre de travail)" {
		t.Errorf("state %q", got)
	}
}
