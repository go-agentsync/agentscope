package ui

import (
	"github.com/go-widgets/mvvmtk"
	"github.com/go-widgets/toolkit"
)

// buildDiagWidgets makes the Diagnostics tab's widgets; their data and bindings
// come from bindDiag.
func (s *Scene) buildDiagWidgets() {
	s.bTable = toolkit.NewTable(diagBudgetColumns(1), nil)
	s.sTable = toolkit.NewTable(diagSpendColumns(1), nil)
	s.bNote = toolkit.NewLabel("")
	s.qTable = toolkit.NewTable(diagQueueColumns(1), nil)
	s.qNote = toolkit.NewLabel("")
	s.rTable = toolkit.NewTable(diagRefusalColumns(1), nil)
	// A click selects a row only while MultiSelect is on (go-widgets/toolkit#595).
	s.rTable.MultiSelect = true
	s.rNote = toolkit.NewLabel("")
	s.rDetail = toolkit.NewWrapList(nil)
	s.tTable = toolkit.NewTable(diagToolColumns(1), nil)
	s.tNote = toolkit.NewLabel("")
	s.cTable = toolkit.NewTable(diagCloneColumns(1), nil)
	s.cNote = toolkit.NewLabel("")
	s.bgTable = toolkit.NewTable(diagBgColumns(1), nil)
	s.bgNote = toolkit.NewLabel("")
}

// bindDiag connects the Diagnostics widgets to the ViewModel.
func (s *Scene) bindDiag(invalidate func()) {
	d := s.vm.Diag
	s.unbind = append(s.unbind,
		mvvmtk.BindTableRows(s.bTable, d.BudgetRows, BudgetLine.Cells, invalidate),
		mvvmtk.BindTableRows(s.sTable, d.Spenders, SpendLine.Cells, invalidate),
		mvvmtk.BindLabel(s.bNote, d.BudgetNote, invalidate),
		mvvmtk.BindTableRows(s.qTable, d.QueueRows, QueueLine.Cells, invalidate),
		mvvmtk.BindLabel(s.qNote, d.QueueNote, invalidate),
		mvvmtk.BindTableRows(s.rTable, d.RefusalRows, RefusalLine.Cells, invalidate),
		mvvmtk.BindTableSelection(s.rTable, d.RefSel, invalidate),
		bindWrapList(s.rDetail, d.RefDetail, invalidate),
		mvvmtk.BindLabel(s.rNote, d.RefusalNote, invalidate),
		mvvmtk.BindTableRows(s.tTable, d.ToolRows, ToolLine.Cells, invalidate),
		mvvmtk.BindLabel(s.tNote, d.ToolNote, invalidate),
		mvvmtk.BindTableRows(s.cTable, d.CloneRows, CloneLine.Cells, invalidate),
		mvvmtk.BindLabel(s.cNote, d.CloneNote, invalidate),
		mvvmtk.BindTableRows(s.bgTable, d.BgRows, BgLine.Cells, invalidate),
		mvvmtk.BindLabel(s.bgNote, d.BgNote, invalidate),
	)
	// The State cell takes the row's level: red for a task with a reason, amber for
	// one whose state is only inferred or that failed.
	s.bgTable.CellFill = func(row, col int) (toolkit.RGBA, bool) {
		if row < 0 || row >= d.BgRows.Len() || col != BgColState {
			return toolkit.RGBA{}, false
		}
		band, ok := levelBand(d.BgRows.At(row).Level)
		if !ok {
			return toolkit.RGBA{}, false
		}
		return PressureColor(band, s.vm.Dark.Get()), true
	}
	// The State cell takes the row's level: red for an orphan worktree, a credential
	// in the remote or commits only here; amber for the other verdicts.
	s.cTable.CellFill = func(row, col int) (toolkit.RGBA, bool) {
		if row < 0 || row >= d.CloneRows.Len() || col != CColState {
			return toolkit.RGBA{}, false
		}
		band, ok := levelBand(d.CloneRows.At(row).Level)
		if !ok {
			return toolkit.RGBA{}, false
		}
		return PressureColor(band, s.vm.Dark.Get()), true
	}
	// The Checksum cell takes the row's level: red for a MISMATCH or an UNVERIFIED
	// tool, amber for one with no sum, a tool behind or built by an older toolchain.
	s.tTable.CellFill = func(row, col int) (toolkit.RGBA, bool) {
		if row < 0 || row >= d.ToolRows.Len() || col != TColSum {
			return toolkit.RGBA{}, false
		}
		band, ok := levelBand(d.ToolRows.At(row).Level)
		if !ok {
			return toolkit.RGBA{}, false
		}
		return PressureColor(band, s.vm.Dark.Get()), true
	}
	// The Alarm cell takes the row's level: red for a burst or a stuck session.
	s.rTable.CellFill = func(row, col int) (toolkit.RGBA, bool) {
		if row < 0 || row >= d.RefusalRows.Len() || col != RColWhy {
			return toolkit.RGBA{}, false
		}
		band, ok := levelBand(d.RefusalRows.At(row).Level)
		if !ok {
			return toolkit.RGBA{}, false
		}
		return PressureColor(band, s.vm.Dark.Get()), true
	}
	// The Holder cell takes the row's level: red for a holder idle while someone
	// waits, amber for a holder that could not be read.
	s.qTable.CellFill = func(row, col int) (toolkit.RGBA, bool) {
		if row < 0 || row >= d.QueueRows.Len() || col != QColHolder {
			return toolkit.RGBA{}, false
		}
		band, ok := levelBand(d.QueueRows.At(row).Level)
		if !ok {
			return toolkit.RGBA{}, false
		}
		return PressureColor(band, s.vm.Dark.Get()), true
	}
	// The Left cell takes its colour from the row's level: green only when the
	// reading is whole, red under a tenth of the limit or after a secondary
	// limit, and no colour at all for a value that was not measured.
	s.bTable.CellFill = func(row, col int) (toolkit.RGBA, bool) {
		if row < 0 || row >= d.BudgetRows.Len() || col != BColLeft {
			return toolkit.RGBA{}, false
		}
		band, ok := levelBand(d.BudgetRows.At(row).Level)
		if !ok {
			return toolkit.RGBA{}, false
		}
		return PressureColor(band, s.vm.Dark.Get()), true
	}
}

// diagPage is the Diagnostics tab: the REST budget over who spent it.
func (s *Scene) diagPage() toolkit.Widget {
	px := s.px
	page := toolkit.NewVBox()
	page.Spacing = px(gap)
	page.AddFlex(card(T("diag.budget"), s.bTable, cardPad), 2)
	page.AddFlex(card(T("diag.spenders"), s.sTable, cardPad), 2)
	page.AddFlex(card(T("diag.leases"), s.qTable, cardPad), 2)
	refs := toolkit.NewHBox()
	refs.Spacing = px(gap)
	refs.AddFlex(s.rTable, 3)
	refs.AddFlex(s.rDetail, 2)
	page.AddFlex(card(T("diag.refusals"), refs, cardPad), 2)
	page.AddFlex(card(T("diag.tools"), s.tTable, cardPad), 2)
	page.AddFlex(card(T("diag.clones"), s.cTable, cardPad), 2)
	page.AddFlex(card(T("diag.background"), s.bgTable, cardPad), 2)
	page.AddFixed(s.bNote, px(toolkit.StatusbarH))
	page.AddFixed(s.qNote, px(toolkit.StatusbarH))
	page.AddFixed(s.rNote, px(toolkit.StatusbarH))
	page.AddFixed(s.tNote, px(toolkit.StatusbarH))
	page.AddFixed(s.cNote, px(toolkit.StatusbarH))
	page.AddFixed(s.bgNote, px(toolkit.StatusbarH))
	return page
}
