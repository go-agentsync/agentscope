package demo

import (
	"slices"
	"testing"
	"time"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-agentsync/agentscope/ui"
)

func TestDiagnoseLastsAboutThreeMinutes(t *testing.T) {
	for _, n := range []string{"diagnose", "diagnose-fr"} {
		sc, err := Lookup(n)
		if err != nil {
			t.Fatal(err)
		}
		var sum time.Duration
		for _, s := range sc.Steps() {
			sum += s.Hold
		}
		if sum < DiagnoseMin || sum > DiagnoseMax {
			t.Errorf("%s: holds sum to %v, want %v to %v", n, sum, DiagnoseMin, DiagnoseMax)
		}
	}
}

func TestDiagnoseCaptionsAreDrawnInBothLanguages(t *testing.T) {
	en, err := Render("diagnose", Options{})
	if err != nil {
		t.Fatal(err)
	}
	fr, err := Render("diagnose-fr", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if en.Duration < DiagnoseMin || en.Duration > DiagnoseMax || fr.Duration != en.Duration || en.Frames != fr.Frames {
		t.Errorf("duration %v / %v, frames %d / %d", en.Duration, fr.Duration, en.Frames, fr.Frames)
	}
	// Every caption title of both catalogs is on screen in one of the two captures
	// (the last captions are shown after the language switch, so in the other one).
	drawn := append(slices.Clone(en.Texts), fr.Texts...)
	for _, caps := range []map[string]string{ui.EnCaptions(), ui.FrCaptions()} {
		for k, v := range caps {
			if k[len(k)-2:] == ".t" && !slices.Contains(drawn, v) {
				t.Errorf("caption title %q is never drawn", v)
			}
		}
	}
}

// A capture published on GitHub is English from the first frame to the last, its
// twin French: the language is read from the view-model as each frame is
// recorded, not from the scenario's text.
func TestDiagnoseNeverLeavesItsLanguage(t *testing.T) {
	for n, want := range map[string]int{"diagnose": langEN, "diagnose-fr": langFR} {
		r, err := Render(n, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if len(r.LangSel) != r.Frames || r.Frames == 0 {
			t.Fatalf("%s: %d language readings for %d frames", n, len(r.LangSel), r.Frames)
		}
		for i, l := range r.LangSel {
			if l != want {
				t.Errorf("%s: frame %d recorded with LangSel %d, want %d", n, i, l, want)
			}
		}
	}
}

func TestDiagnoseExtendsTheDemoWithoutLeakingTheDefault(t *testing.T) {
	s := DiagSnapshot(DiagOpts{Guard: GuardMeasured})
	if len(s.Anomalies) != 3 || s.Guardrails == nil || len(s.Guardrails.Rows) != 6 {
		t.Fatalf("anomalies %d, guardrails %v", len(s.Anomalies), s.Guardrails)
	}
	if DiagSnapshot(DiagOpts{Guard: GuardNone}).Guardrails != nil {
		t.Error("GuardNone must carry no guardrails")
	}
	if g := DiagSnapshot(DiagOpts{Guard: GuardUnread}).Guardrails; g == nil || g.RecurMeasured || g.RecurErr == "" {
		t.Errorf("unread: %+v", g)
	}
	if u := DiagSnapshot(DiagOpts{QuotaErr: true, PersonalAlias: "X"}).Usage; u.QuotaErr == "" || u.Accounts[1].Alias != "X" {
		t.Errorf("quota error / alias not applied: %+v", u)
	}
	if DiagSnapshot(DiagOpts{Queues: QueueNone}).Queues != nil {
		t.Error("QueueNone must carry no queues")
	}
	if q := DiagSnapshot(DiagOpts{Queues: QueueWaiting}).Queues; q == nil || len(q.Rows) != 2 || q.Unread != 1 {
		t.Errorf("waiting: %+v", q)
	}
	if DiagSnapshot(DiagOpts{Refusals: RefusalNone}).Refusals != nil {
		t.Error("RefusalNone must carry no refusals")
	}
	if r := DiagSnapshot(DiagOpts{Refusals: RefusalBurst}).Refusals; r == nil || len(r.Rows) != 2 || r.Rows[0].Level() != model.LevelRed || r.Rows[1].Level() != model.LevelGreen || r.Check.Disagree() {
		t.Errorf("burst: %+v", r)
	}
	if DiagSnapshot(DiagOpts{Tools: ToolNone}).Tools != nil {
		t.Error("ToolNone must carry no tools")
	}
	if v := DiagSnapshot(DiagOpts{Tools: ToolTrouble}).Tools; v == nil || len(v.Rows) != 5 || v.Level() != model.LevelRed ||
		v.Rows[0].Level() != model.LevelRed || v.Rows[1].Level() != model.LevelAmber || v.NoSum != 2 {
		t.Errorf("trouble: %+v", v)
	}
	if DiagSnapshot(DiagOpts{Clones: CloneNone}).Clones != nil {
		t.Error("CloneNone must carry no clones")
	}
	if v := DiagSnapshot(DiagOpts{Clones: CloneTrouble}).Clones; v == nil || len(v.Rows) != 5 || v.Level() != model.LevelRed ||
		v.Rows[0].Level() != model.LevelRed || v.Rows[1].Level() != model.LevelRed || v.Rows[2].Level() != model.LevelAmber || v.Ahead != 1 {
		t.Errorf("clones trouble: %+v", v)
	}
	if DiagSnapshot(DiagOpts{Background: BgNone}).Background != nil {
		t.Error("BgNone must carry no background tasks")
	}
	if v := DiagSnapshot(DiagOpts{Background: BgTrouble}).Background; v == nil || len(v.Rows) != 6 || v.Level() != model.LevelRed ||
		v.Rows[0].Level() != model.LevelRed || v.Rows[3].Level() != model.LevelRed || v.Rows[4].Level() != model.LevelAmber || v.Storms != 1 {
		t.Errorf("background trouble: %+v", v)
	}
}
