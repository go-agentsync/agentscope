package demo

import (
	"time"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-agentsync/agentscope/ui"
)

// The diagnose capture teaches how to read a diagnosis off the screen, one
// caption per feature, in this order: connection, graph, sessions, context
// pressure, sub-agents, leases, tells, anomalies, filters, quota, guardrails,
// then preferences and the end of the stream. It is driven only through the
// view-model, like every scenario.

const (
	// DiagnoseMin and DiagnoseMax bound the capture's duration: about three minutes
	// and a half (the sum of the holds is 3m21s with the tools, clones and
	// background steps, 3m17.25s before the last, 3m09.75s before the tools, against
	// the former ceiling of 3m10s).
	DiagnoseMin = 170 * time.Second
	DiagnoseMax = 205 * time.Second
)

// Language settings of Prefs.LangSel.
const (
	langEN = 1
	langFR = 2
)

func secs(n int) time.Duration { return time.Duration(n) * time.Second }

// diagnoseSteps is the capture, played in language start from the first frame to
// the last: a capture published on GitHub is English, its twin is French.
func diagnoseSteps(start int) []Step {
	o := DiagOpts{Guard: GuardMeasured}
	show := func(e *Env) {
		e.VM.SetConn("connected", "")
		e.VM.Apply(DiagSnapshot(o))
	}
	// at captions the step, then runs its changes.
	at := func(hold time.Duration, id string, do ...func(*Env)) Step {
		return Step{hold * 3 / 4, func(e *Env) { // a caption is held for three quarters of its nominal reading time
			for _, d := range do {
				if d != nil {
					d(e)
				}
			}
			e.VM.Caption.Set(id)
		}}
	}
	sel := func(sessions int) func(*Env) {
		return func(e *Env) { e.VM.Graph.Selected.Set("node:s:" + model.ShortID(sessionID(sessions))) }
	}
	tab := func(t int) func(*Env) { return func(e *Env) { e.VM.Tab.Set(t) } }

	steps := []Step{
		at(secs(7), "intro", setPrefs(1, start), func(e *Env) { e.VM.SetConn("connecting", "") }),
		at(secs(7), "dial", func(e *Env) { e.VM.SetConn("dial", "connection refused") }),
		at(secs(9), "live", show),
		at(secs(7), "panel", func(e *Env) { e.VM.PanelOpen.Set(true) }),
		at(secs(7), "resize", func(e *Env) { e.VM.PanelW.Set(e.VM.PanelW.Get() + 120) }),

		// Context pressure and sub-agents.
		at(secs(8), "context", sel(0)),
		at(secs(8), "agent", func(e *Env) { e.VM.Graph.Selected.Set("node:a:" + model.ShortID(sessionID(0)) + ":a00") }),

		// Leases: held while idle, no transcript, expired.
		at(secs(7), "idle", sel(3)),
		at(secs(7), "orphan", sel(5)),
		at(secs(8), "expired", sel(4), func(e *Env) { e.VM.ShowExpired.Set(true) }),
		at(secs(7), "org", func(e *Env) { e.VM.Expanded.Append("example-labs") }),
		at(secs(7), "tell", func(e *Env) { e.VM.Graph.Selected.Set("edge:tl:0") }),
		at(secs(8), "anom", func(e *Env) { e.VM.Graph.Selected.Set("") }),

		// Search and filters.
		at(secs(6), "search", func(e *Env) { e.VM.Query.Set("rate") }),
		at(secs(7), "filters", func(e *Env) {
			e.VM.Query.Set("")
			e.VM.Filters.State.Set(ui.StateActive)
			e.VM.Filters.Last.Set(2)
		}),
		at(secs(4), "clear", func(e *Env) { e.VM.Filters.Clear.Execute() }),

		// Quota.
		at(secs(8), "quota", tab(ui.TabQuota), func(e *Env) { e.VM.Account.Set(0) }),
		at(secs(8), "near", func(e *Env) { e.VM.Account.Set(1) }),
		at(secs(4), "span5", func(e *Env) { e.VM.Span.Set(ui.SpanShort) }),
		at(secs(4), "span4", func(e *Env) { e.VM.Span.Set(ui.SpanWeeks) }),
		at(secs(5), "kind", func(e *Env) { e.VM.Kind.Set(ui.KindCacheRead) }),
		at(secs(8), "capacity", func(e *Env) { e.VM.Account.Set(0); e.VM.CapSel.Set(2) }),
		at(secs(6), "notes", func(e *Env) { o.QuotaErr = true; show(e) }),
		at(secs(4), "rename", func(e *Env) { e.VM.CapSel.Set(1); e.VM.Rename.Begin.Execute() }),
		{secs(3), func(e *Env) { e.VM.Rename.Text.Set("Side project") }},
		{secs(3), func(e *Env) {
			e.VM.Rename.Send = func(_, name string) {
				o.PersonalAlias = name
				show(e)
				e.VM.Rename.Done(nil)
			}
			e.VM.Rename.Confirm.Execute()
		}},
		at(secs(3), "colour", func(e *Env) { e.VM.CapSel.Set(0); e.VM.Color.Begin.Execute() }),
		{secs(3), func(e *Env) { e.VM.Color.Pick.Set(ui.PickRGB(0xD5, 0x5E, 0x00)) }},
		{secs(3), func(e *Env) {
			e.VM.Color.Send = func(_, c string) {
				o.LabColor = c
				show(e)
				e.VM.Color.Done(nil)
			}
			e.VM.Color.Confirm.Execute()
		}},

		// Guardrails.
		at(secs(7), "guard", tab(ui.TabGuardrails)),
		at(secs(8), "lesson", func(e *Env) { e.VM.Guard.Sel.Set(0) }),
		at(secs(7), "dec", func(e *Env) { e.VM.Guard.Decision.Set(2); e.VM.Guard.SetSort(ui.GColAfter, true) }),
		at(secs(7), "unread", func(e *Env) { e.VM.Guard.Decision.Set(0); o.Guard = GuardUnread; show(e) }),

		// The Diagnostics tab: the REST budget, then a view that measured nothing.
		at(secs(6), "budget", tab(ui.TabDiagnostics), func(e *Env) { o.Budget = BudgetRunning; show(e) }),
		at(secs(5), "budgetgap", func(e *Env) { o.Budget = BudgetUnread; show(e) }),
		at(secs(5), "queue", func(e *Env) { o.Queues = QueueWaiting; show(e) }),

		at(secs(5), "refusals", func(e *Env) { o.Refusals = RefusalBurst; show(e) }),
		{secs(3), func(e *Env) { e.VM.Diag.RefSel.Set(0) }},
		at(secs(5), "tools", func(e *Env) { o.Tools = ToolTrouble; show(e) }),
		at(secs(5), "clones", func(e *Env) { o.Clones = CloneTrouble; show(e) }),
		at(secs(5), "background", func(e *Env) { o.Background = BgTrouble; show(e) }),

		// Preferences, then the end of the stream.
		at(secs(4), "dark", tab(ui.TabGraph), setPrefs(2, start)),
		// The language caption describes the selector without using it: the capture
		// stays in its own language from the first frame to the last.
		at(secs(4), "lang"),
		at(secs(5), "lost", func(e *Env) { e.VM.SetConn("lost", "") }),
		at(secs(6), "ended", func(e *Env) { e.VM.SetConn("ended", "") }),
	}
	return steps
}

func init() {
	scenarios = append(scenarios,
		Scenario{"diagnose", "agentscope diagnose: how to find what is wrong, in English", func() []Step { return diagnoseSteps(langEN) }},
		Scenario{"diagnose-fr", "agentscope diagnostic : trouver ce qui ne va pas, en français", func() []Step { return diagnoseSteps(langFR) }},
	)
}
