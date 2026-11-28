package demo

import (
	"slices"
	"testing"
	"time"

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
}
