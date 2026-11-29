package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/go-agentsync/agentscope/model"
)

func queueSnap(q *model.Queues) model.Snapshot {
	s := snapWith(nil)
	s.Queues = q
	return s
}

func queueScene(t *testing.T, q *model.Queues) *Scene {
	t.Helper()
	s := newScene(t)
	s.VM().Apply(queueSnap(q))
	s.VM().Tab.Set(TabDiagnostics)
	return s
}

func busyQueues() *model.Queues {
	return &model.Queues{
		At:   diagNow.Unix(),
		Cell: model.Cell{State: model.Measured},
		Rows: []model.QueueRow{{
			Resource: "go-agentsync/agentscope", Holder: "aaaaaaaa-1111", HolderKnown: true, Expires: diagNow.Add(20 * time.Minute).Unix(),
			Waiters: []model.QueueWaiter{
				{Session: "bbbbbbbb-2222", Since: diagNow.Add(-5 * time.Minute).Unix(), Position: 1},
				{Session: "cccccccc-3333", Since: diagNow.Add(-2 * time.Minute).Unix(), Position: 2},
			},
		}},
	}
}

func TestQueuePaneShowsHolderAndWaitersInOrder(t *testing.T) {
	s := queueScene(t, busyQueues())
	if len(s.qTable.Rows) != 1 {
		t.Fatalf("%d rows", len(s.qTable.Rows))
	}
	got := strings.Join(s.qTable.Rows[0], "|")
	for _, want := range []string{"go-agentsync/agentscope", "aaaaaaaa", "1 bbbbbbbb (5m), 2 cccccccc (2m)"} {
		if !strings.Contains(got, want) {
			t.Errorf("row %q lacks %q", got, want)
		}
	}
	if strings.Contains(got, "idle") || s.VM().Diag.QueueRows.At(0).Level != model.LevelGreen {
		t.Fatalf("a busy holder is not idle nor red: %q", got)
	}
	if n := s.VM().Diag.QueueNote.Get(); !strings.Contains(n, "idle while others wait is red") {
		t.Fatalf("note = %q", n)
	}
	pixels(s)
	s.VM().Dark.Set(true)
	pixels(s)
}

func TestAnIdleHolderWithWaitersIsRedAndSaidInWords(t *testing.T) {
	q := busyQueues()
	q.Rows[0].Idle = true
	s := queueScene(t, q)
	l := s.VM().Diag.QueueRows.At(0)
	if l.Level != model.LevelRed || !strings.Contains(l.Holder, "(idle)") {
		t.Fatalf("line = %+v", l)
	}
	if c, ok := s.qTable.CellFill(0, QColHolder); !ok || c != PressureColor(model.Bands-1, false) {
		t.Fatalf("fill = %v %v", c, ok)
	}
}

func TestQueueHolderStates(t *testing.T) {
	free := queueLine(model.QueueRow{Resource: "a/b", HolderKnown: true, Waiters: []model.QueueWaiter{{Session: "s", Position: 1}}}, diagNow)
	if free.Holder != "free" || free.Expires != "-" || free.Level != model.LevelGreen {
		t.Fatalf("free = %+v", free)
	}
	unk := queueLine(model.QueueRow{Resource: "a/b"}, diagNow)
	if unk.Holder != "unknown" || unk.Level != model.LevelAmber {
		t.Fatalf("unknown = %+v", unk)
	}
}

func TestQueueNoteSaysEveryStateInWords(t *testing.T) {
	for name, c := range map[string]struct {
		q    *model.Queues
		want string
	}{
		"absent":      {nil, "reading the lease queues..."},
		"unmeasured":  {&model.Queues{Cell: model.Cell{State: model.NotMeasured, Reason: "cannot list the queue directory: not a directory"}}, "not measured: cannot list the queue directory: not a directory"},
		"partial":     {&model.Queues{Cell: model.Cell{State: model.Partial, Reason: "1 queue file(s) unreadable"}, Unread: 1}, "partly measured: 1 queue file(s) unreadable"},
		"never":       {&model.Queues{Cell: model.Cell{State: model.Measured}, NeverCreated: true}, "none yet: agentsync's lock directory does not exist"},
		"empty":       {&model.Queues{Cell: model.Cell{State: model.Measured}}, "no one is waiting for anything"},
		"unread kept": {&model.Queues{Cell: model.Cell{State: model.Measured}, Unread: 2}, "no one is waiting for anything; 2 queue file(s) unreadable"},
	} {
		if got := queueNote(c.q); got != c.want {
			t.Errorf("%s: note %q, want %q", name, got, c.want)
		}
	}
}

func TestUnmeasuredQueuesShowNoRowsAndNothingGreen(t *testing.T) {
	q := &model.Queues{At: diagNow.Unix(), Cell: model.Cell{State: model.NotMeasured, Reason: "boom"}}
	s := queueScene(t, q)
	if s.VM().Diag.QueueRows.Len() != 0 || s.VM().Diag.QueueNote.Get() != "not measured: boom" {
		t.Fatalf("rows %d note %q", s.VM().Diag.QueueRows.Len(), s.VM().Diag.QueueNote.Get())
	}
	pixels(s)
}

func TestQueueCellFillColoursOnlyTheHolderOfAnExistingRow(t *testing.T) {
	q := busyQueues()
	q.Rows = append(q.Rows, model.QueueRow{Resource: "x/y"}) // unknown holder: amber
	s := queueScene(t, q)
	fill := s.qTable.CellFill
	if _, ok := fill(0, QColHolder); !ok {
		t.Fatal("a measured row's Holder cell has no colour")
	}
	if _, ok := fill(1, QColHolder); !ok {
		t.Fatal("an unknown holder is amber, not uncoloured")
	}
	for _, rc := range [][2]int{{0, QColHolder + 1}, {0, QColHolder - 1}, {-1, QColHolder}, {2, QColHolder}} {
		if _, ok := fill(rc[0], rc[1]); ok {
			t.Fatalf("cell %v is coloured", rc)
		}
	}
	// A row that was not measured at all (grey) has no colour either.
	s.VM().Diag.QueueRows.Append(QueueLine{Resource: "z/z", Level: model.LevelGrey})
	if _, ok := fill(2, QColHolder); ok {
		t.Fatal("a grey row is coloured")
	}
}

func TestQueuesFollowTheLanguage(t *testing.T) {
	s := queueScene(t, busyQueues())
	d := s.VM().Diag
	s.VM().Prefs.LangSel.Set(2) // French
	defer s.VM().Prefs.LangSel.Set(1)
	if !strings.Contains(d.QueueNote.Get(), "détenteur") || QueueTitles()[1] != "Détenteur" {
		t.Fatalf("note %q", d.QueueNote.Get())
	}
}
