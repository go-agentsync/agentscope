package budget

import (
	"context"
	"testing"
	"time"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-gitsafe/gitsafe/ghbudget"
)

// A view whose every part was read says so: no reason, state Measured.
func TestFullyReadViewIsMeasured(t *testing.T) {
	srv := &rateServer{body: body(4500, t0.Add(time.Hour))}
	e, _, led := fixture(t, srv, true)
	fp := ghbudget.Fingerprint(secret)
	reset := t0.Add(50 * time.Minute)
	writeLedger(t, led, call(t0.Add(-10*time.Second), "aaaaaaaa-1111", "ghget", fp, 10, 4990, reset, ""))
	v := e.View(context.Background())
	if v.Cell.State != model.Measured || v.Cell.Reason != "" {
		t.Fatalf("cell = %+v, want measured with no reason", v.Cell)
	}
}

// Spenders are ordered by units, then session, then program.
func TestSpenderOrder(t *testing.T) {
	srv := &rateServer{body: body(4500, t0.Add(time.Hour))}
	e, _, led := fixture(t, srv, true)
	fp := ghbudget.Fingerprint(secret)
	reset := t0.Add(50 * time.Minute)
	writeLedger(t, led,
		call(t0.Add(-50*time.Second), "bbbbbbbb-2222", "ghget", fp, 10, 4990, reset, ""),
		call(t0.Add(-40*time.Second), "bbbbbbbb-2222", "ghget", fp, 11, 4989, reset, ""),
		call(t0.Add(-30*time.Second), "aaaaaaaa-1111", "zz", fp, 12, 4988, reset, ""),
		call(t0.Add(-20*time.Second), "cccccccc-3333", "aa", fp, 13, 4987, reset, ""),
	)
	v := e.View(context.Background())
	if len(v.Spenders) < 3 {
		t.Fatalf("spenders = %+v", v.Spenders)
	}
	for i := 1; i < len(v.Spenders); i++ {
		a, b := v.Spenders[i-1], v.Spenders[i]
		switch {
		case a.Units < b.Units:
			t.Fatalf("units rise at %d: %+v", i, v.Spenders)
		case a.Units == b.Units && a.Session > b.Session:
			t.Fatalf("equal units, sessions out of order at %d: %+v", i, v.Spenders)
		case a.Units == b.Units && a.Session == b.Session && a.Program > b.Program:
			t.Fatalf("programs out of order at %d: %+v", i, v.Spenders)
		}
	}
	if v.Spenders[0].Session != "bbbbbbbb" {
		t.Fatalf("heaviest spender first: %+v", v.Spenders)
	}
}

// Rows are ordered by token fingerprint first, then resource.
func TestRowOrderTokenThenResource(t *testing.T) {
	srv := &rateServer{body: body(4500, t0.Add(time.Hour))}
	e, _, led := fixture(t, srv, false)
	reset := t0.Add(50 * time.Minute)
	writeLedger(t, led,
		call(t0.Add(-10*time.Second), "aaaaaaaa-1111", "ghget", "ffff0000", 10, 4990, reset, ""),
		call(t0.Add(-9*time.Second), "aaaaaaaa-1111", "ghget", "0000aaaa", 10, 4990, reset, `,"resource":"graphql"`),
	)
	v := e.View(context.Background())
	if len(v.Rows) != 2 {
		t.Fatalf("rows = %+v", v.Rows)
	}
	if v.Rows[0].Token != "0000aaaa" || v.Rows[1].Token != "ffff0000" {
		t.Fatalf("rows not ordered by token first: %+v", v.Rows)
	}
}
