package ui

import (
	"strconv"
	"time"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-widgets/mvvm"
	"github.com/go-widgets/toolkit"
)

// The REST budget pane of the Diagnostics tab: one row per token fingerprint and
// resource, then who spent the last hour. A value that was not measured is "not
// measured", never 0, and only a measured value can be green.

// The columns of the budget table.
const (
	BColToken = iota
	BColResource
	BColLeft
	BColReset
	BColRead
)

// BudgetTitles are the budget table's column titles, in the language in use.
func BudgetTitles() []string {
	return []string{T("bcol.token"), T("bcol.resource"), T("bcol.left"), T("bcol.reset"), T("bcol.read")}
}

// SpendTitles are the spenders table's column titles.
func SpendTitles() []string {
	return []string{T("scol.session"), T("scol.program"), T("scol.calls"), T("scol.units")}
}

// BudgetLine is one row of the budget table.
type BudgetLine struct {
	Token, Resource, Left, Reset, Read string
	Level                              model.Level
}

// Cells are the row as the table shows it.
func (r BudgetLine) Cells() []string {
	return []string{r.Token, r.Resource, r.Left, r.Reset, r.Read}
}

// SpendLine is one row of the spenders table.
type SpendLine struct {
	Session, Program, Calls, Units string
}

// Cells are the row as the table shows it.
func (r SpendLine) Cells() []string { return []string{r.Session, r.Program, r.Calls, r.Units} }

// fingerprintChars bounds what a ledger-supplied fingerprint can put on screen.
const fingerprintChars = 16

// budgetLine builds a row at now.
func budgetLine(r model.BudgetRow, now time.Time) BudgetLine {
	l := BudgetLine{Token: model.Truncate(r.Token, fingerprintChars), Resource: model.Truncate(r.Resource, 16), Level: r.Level(now)}
	if r.File != "" {
		l.Token += " (" + model.Truncate(r.File, 20) + ")"
	}
	if r.Limit > 0 && r.Observed != 0 {
		l.Left = Tf("bd.left", r.Remaining, r.Limit, int(100*float64(r.Remaining)/float64(r.Limit)))
		l.Read = Tf("bd.read", ago(now, time.Unix(r.Observed, 0)), r.Source)
	} else {
		l.Left, l.Read = T("diag.notmeasured"), "-"
	}
	switch reset := time.Unix(r.Reset, 0); {
	case r.Reset == 0:
		l.Reset = "-"
	case !reset.After(now):
		l.Reset = Tf("bd.resetpast", clock(r.Reset))
	default:
		l.Reset = Tf("bd.resetin", clock(r.Reset), int(reset.Sub(now).Minutes())+1)
	}
	if r.Secondary != 0 && l.Level == model.LevelRed {
		l.Left += Tf("bd.secondary", ago(now, time.Unix(r.Secondary, 0)))
	}
	return l
}

// spendLines are the spenders table's rows: the sessions and programs the ledger
// names, then the unattributed line, which is "not measured" (never 0) when the
// ledger held nothing to attribute from.
func spendLines(b *model.Budget) []SpendLine {
	var out []SpendLine
	for _, s := range b.Spenders {
		who := s.Session
		if who == "" {
			who = T("bd.nosession")
		}
		out = append(out, SpendLine{Session: model.Truncate(who, 12), Program: model.Truncate(s.Program, 24), Calls: strconv.Itoa(s.Calls), Units: strconv.Itoa(s.Units)})
	}
	un := T("diag.notmeasured")
	if b.UnattributedKnown {
		un = strconv.Itoa(b.Unattributed)
	}
	return append(out, SpendLine{Session: "-", Program: T("bd.unattributed"), Calls: "-", Units: un})
}

// budgetNote is the line under the pane: what was not measured, and why.
func budgetNote(b *model.Budget) string {
	switch {
	case b == nil:
		return T("bd.reading")
	case b.Cell.State == model.NotMeasured:
		return Tf("diag.notmeasuredwhy", b.Cell.Reason)
	case b.Cell.State == model.Partial:
		return Tf("diag.partialwhy", b.Cell.Reason)
	}
	return T("bd.ok")
}

// DiagState is the Diagnostics tab's state: the REST budget pane's data and rows.
type DiagState struct {
	Budget     *mvvm.Observable[*model.Budget]
	BudgetRows *mvvm.ObservableList[BudgetLine]
	Spenders   *mvvm.ObservableList[SpendLine]
	// BudgetNote says what the budget pane could not measure.
	BudgetNote *mvvm.Observable[string]

	// The lease queue pane (see diag_queues.go).
	Queues    *mvvm.Observable[*model.Queues]
	QueueRows *mvvm.ObservableList[QueueLine]
	QueueNote *mvvm.Observable[string]

	// The refusals pane (see diag_refusals.go): RefSel is the selected row and
	// RefDetail the gates' latest words to that session.
	Refusals    *mvvm.Observable[*model.Refusals]
	RefusalRows *mvvm.ObservableList[RefusalLine]
	RefusalNote *mvvm.Observable[string]
	RefSel      *mvvm.Observable[int]
	RefDetail   *mvvm.ObservableList[string]

	// The tools pane (see diag_tools.go).
	Tools    *mvvm.Observable[*model.Tools]
	ToolRows *mvvm.ObservableList[ToolLine]
	ToolNote *mvvm.Observable[string]

	// The clones pane (see diag_clones.go).
	Clones    *mvvm.Observable[*model.Clones]
	CloneRows *mvvm.ObservableList[CloneLine]
	CloneNote *mvvm.Observable[string]

	// The background-tasks pane (see diag_background.go).
	Background *mvvm.Observable[*model.Background]
	BgRows     *mvvm.ObservableList[BgLine]
	BgNote     *mvvm.Observable[string]
}

func newDiagState() *DiagState {
	d := &DiagState{
		Budget:     mvvm.NewObservable[*model.Budget](nil),
		BudgetRows: mvvm.NewObservableList[BudgetLine](),
		Spenders:   mvvm.NewObservableList[SpendLine](),
		BudgetNote: mvvm.NewObservable(T("bd.reading")),
		Queues:     mvvm.NewObservable[*model.Queues](nil),
		QueueRows:  mvvm.NewObservableList[QueueLine](),
		QueueNote:  mvvm.NewObservable(T("q.reading")),

		Refusals:    mvvm.NewObservable[*model.Refusals](nil),
		RefusalRows: mvvm.NewObservableList[RefusalLine](),
		RefusalNote: mvvm.NewObservable(T("r.reading")),
		RefSel:      mvvm.NewObservable(-1),
		RefDetail:   mvvm.NewObservableList[string](),

		Tools:    mvvm.NewObservable[*model.Tools](nil),
		ToolRows: mvvm.NewObservableList[ToolLine](),
		ToolNote: mvvm.NewObservable(T("t.reading")),

		Clones:    mvvm.NewObservable[*model.Clones](nil),
		CloneRows: mvvm.NewObservableList[CloneLine](),
		CloneNote: mvvm.NewObservable(T("c.reading")),

		Background: mvvm.NewObservable[*model.Background](nil),
		BgRows:     mvvm.NewObservableList[BgLine](),
		BgNote:     mvvm.NewObservable(T("bg.reading")),
	}
	setList(d.RefDetail, []string{T("r.sel")})
	d.Budget.SubscribeChanged(d.onBudget)
	d.Queues.SubscribeChanged(d.onQueues)
	d.Refusals.SubscribeChanged(d.onRefusals)
	d.RefSel.SubscribeChanged(d.onRefSel)
	d.Tools.SubscribeChanged(d.onTools)
	d.Clones.SubscribeChanged(d.onClones)
	d.Background.SubscribeChanged(d.onBackground)
	return d
}

// onBudget rebuilds the budget rows and the note from the data.
func (d *DiagState) onBudget() {
	b := d.Budget.Get()
	var rows []BudgetLine
	var spend []SpendLine
	if b != nil {
		now := time.Unix(b.At, 0)
		for _, r := range b.Rows {
			rows = append(rows, budgetLine(r, now))
		}
		spend = spendLines(b)
	}
	setList(d.BudgetRows, rows)
	setList(d.Spenders, spend)
	d.BudgetNote.Set(budgetNote(b))
}

// relocalize says every text of the tab again in the language now in force.
func (d *DiagState) relocalize() {
	d.onBudget()
	d.onQueues()
	d.onRefusals()
	d.onTools()
	d.onClones()
	d.onBackground()
}

// levelBand maps a cell's level to the pressure band that colours it; grey (not
// measured) has none and is left uncoloured.
func levelBand(l model.Level) (band int, ok bool) {
	switch l {
	case model.LevelGreen:
		return model.BandCalm, true
	case model.LevelAmber:
		return model.BandWarm, true
	case model.LevelRed:
		return model.Bands - 1, true
	}
	return 0, false
}

func diagBudgetColumns(scale float64) []toolkit.TableColumn {
	w := func(v int) int { return int(float64(v)*scale + 0.5) }
	widths := []int{0, w(70), 0, w(150), w(150)}
	return tableCols(BudgetTitles(), widths)
}

func diagSpendColumns(scale float64) []toolkit.TableColumn {
	w := func(v int) int { return int(float64(v)*scale + 0.5) }
	return tableCols(SpendTitles(), []int{w(100), 0, w(60), w(60)})
}

func tableCols(titles []string, widths []int) []toolkit.TableColumn {
	cols := make([]toolkit.TableColumn, len(titles))
	for i, t := range titles {
		cols[i] = toolkit.TableColumn{Title: t, Width: widths[i]}
	}
	return cols
}
