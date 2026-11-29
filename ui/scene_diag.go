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
}

// bindDiag connects the Diagnostics widgets to the ViewModel.
func (s *Scene) bindDiag(invalidate func()) {
	d := s.vm.Diag
	s.unbind = append(s.unbind,
		mvvmtk.BindTableRows(s.bTable, d.BudgetRows, BudgetLine.Cells, invalidate),
		mvvmtk.BindTableRows(s.sTable, d.Spenders, SpendLine.Cells, invalidate),
		mvvmtk.BindLabel(s.bNote, d.BudgetNote, invalidate),
	)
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
	page.AddFlex(card(T("diag.spenders"), s.sTable, cardPad), 3)
	page.AddFixed(s.bNote, px(toolkit.StatusbarH))
	return page
}
