package ui

import (
	"testing"

	"github.com/go-agentsync/agentscope/model"
)

// A spender the ledger could not tie to a session says so instead of a blank.
func TestSpenderWithoutASessionIsNamed(t *testing.T) {
	b := &model.Budget{Spenders: []model.BudgetSpender{{Program: "ratewait", Calls: 3, Units: 3}}}
	got := spendLines(b)
	if len(got) != 2 || got[0].Session == "" || got[0].Session == "-" {
		t.Fatalf("lines = %+v", got)
	}
}

// Only the Left cell of an existing, measured row is coloured; out-of-range
// rows, other columns and a value that was not measured get no colour.
func TestBudgetCellFillOnlyColoursTheLeftCellOfAMeasuredRow(t *testing.T) {
	b := healthyBudget()
	b.Rows = append(b.Rows, model.BudgetRow{Token: "x", Resource: "graphql"}) // no limit: not measured, grey
	s := diagScene(t, b)
	fill := s.bTable.CellFill
	if _, ok := fill(0, BColLeft); !ok {
		t.Fatal("a measured row's Left cell has no colour")
	}
	if _, ok := fill(0, BColLeft+1); ok {
		t.Fatal("another column is coloured")
	}
	if _, ok := fill(0, BColLeft-1); ok {
		t.Fatal("another column is coloured")
	}
	if _, ok := fill(-1, BColLeft); ok {
		t.Fatal("row -1 is coloured")
	}
	if _, ok := fill(2, BColLeft); ok {
		t.Fatal("a row past the end is coloured")
	}
	if _, ok := fill(1, BColLeft); ok {
		t.Fatal("a row that was not measured is coloured")
	}
}
