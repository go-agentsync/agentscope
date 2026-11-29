package queues

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-agentsync/agentsync/lease"
)

var t0 = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

// fixture is a claude directory with a lock directory and a store over it whose
// clock the test moves.
type fixture struct {
	claude string
	st     lease.Store
	now    time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{claude: t.TempDir(), now: t0}
	dir := Dir(f.claude)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	f.st = lease.Store{Dir: dir, Now: func() time.Time { return f.now }, Idle: DefaultIdle}
	return f
}

func (f *fixture) build() *model.Queues {
	return Build(Config{ClaudeDir: f.claude, Now: func() time.Time { return f.now }})
}

func (f *fixture) hold(t *testing.T, res, owner string) {
	t.Helper()
	if _, err := f.st.Acquire(res, owner, "test", time.Hour); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) wait(t *testing.T, res, owner string) {
	t.Helper()
	if _, err := f.st.Wait(res, owner, f.now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
}

func TestADirectoryNeverCreatedIsNoneYetNotAFailure(t *testing.T) {
	q := Build(Config{ClaudeDir: t.TempDir(), Now: func() time.Time { return t0 }})
	if !q.NeverCreated || q.Cell.State != model.Measured || len(q.Rows) != 0 || q.At != t0.Unix() {
		t.Fatalf("view = %+v", q)
	}
}

func TestAnEmptyDirectoryIsMeasuredWithNoRows(t *testing.T) {
	q := newFixture(t).build()
	if q.NeverCreated || q.Cell.State != model.Measured || len(q.Rows) != 0 || q.Unread != 0 {
		t.Fatalf("view = %+v", q)
	}
}

func TestAnUnlistableDirectoryIsNotMeasuredAndNamesNoPath(t *testing.T) {
	claude := t.TempDir()
	if err := os.MkdirAll(filepath.Join(claude, "agentsync"), 0o700); err != nil {
		t.Fatal(err)
	}
	// "locks" is a file: listing it fails with something other than not-exist.
	if err := os.WriteFile(Dir(claude), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	q := Build(Config{ClaudeDir: claude, Now: func() time.Time { return t0 }})
	if q.Cell.State != model.NotMeasured || q.NeverCreated || len(q.Rows) != 0 {
		t.Fatalf("view = %+v", q)
	}
	if !strings.HasPrefix(q.Cell.Reason, "cannot list the queue directory: ") || strings.Contains(q.Cell.Reason, claude) {
		t.Fatalf("reason = %q", q.Cell.Reason)
	}
}

func TestALineShowsHolderAndWaitersInOrder(t *testing.T) {
	f := newFixture(t)
	f.hold(t, "go-agentsync/agentscope", "holder-1")
	f.wait(t, "go-agentsync/agentscope", "second")
	f.now = f.now.Add(time.Minute)
	f.wait(t, "go-agentsync/agentscope", "third")
	f.hold(t, "acme/other", "holder-2")
	f.wait(t, "acme/other", "solo")

	q := f.build()
	if q.Cell.State != model.Measured || len(q.Rows) != 2 || q.Rows[0].Resource != "acme/other" {
		t.Fatalf("view = %+v", q)
	}
	r := q.Rows[1]
	if r.Holder != "holder-1" || !r.HolderKnown || r.Idle || r.Expires != t0.Add(time.Hour).Unix() {
		t.Fatalf("row = %+v", r)
	}
	if len(r.Waiters) != 2 || r.Waiters[0].Session != "second" || r.Waiters[0].Position != 1 ||
		r.Waiters[1].Session != "third" || r.Waiters[1].Position != 2 || r.Waiters[1].Since != f.now.Unix() {
		t.Fatalf("waiters = %+v", r.Waiters)
	}
	if r.Level() != model.LevelGreen {
		t.Fatalf("level = %v", r.Level())
	}
}

func TestAnIdleHolderWithSomeoneWaitingIsRed(t *testing.T) {
	f := newFixture(t)
	f.hold(t, "go-agentsync/agentscope", "holder-1")
	f.wait(t, "go-agentsync/agentscope", "second")
	f.now = f.now.Add(DefaultIdle) // no touch since the claim: idle exactly at the limit
	r := f.build().Rows[0]
	if !r.Idle || r.Level() != model.LevelRed {
		t.Fatalf("row = %+v level %v", r, r.Level())
	}
	// One minute before the limit the holder is still busy.
	f.now = t0.Add(DefaultIdle - time.Minute)
	if r := f.build().Rows[0]; r.Idle {
		t.Fatalf("row = %+v", r)
	}
}

func TestAnExpiredLeaseHasNoHolder(t *testing.T) {
	f := newFixture(t)
	f.hold(t, "go-agentsync/agentscope", "gone")
	f.wait(t, "go-agentsync/agentscope", "second")
	f.now = t0.Add(61 * time.Minute) // the lease ran out an hour after the claim; the waiter renews its place
	if _, err := f.st.Wait("go-agentsync/agentscope", "second", f.now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	r := f.build().Rows[0]
	if r.Holder != "" || r.Expires != 0 || r.Idle || !r.HolderKnown {
		t.Fatalf("row = %+v", r)
	}
}

func TestACorruptQueueFileIsCountedNeverHidden(t *testing.T) {
	f := newFixture(t)
	f.hold(t, "go-agentsync/agentscope", "holder-1")
	f.wait(t, "go-agentsync/agentscope", "second")
	if err := os.WriteFile(filepath.Join(f.st.Dir, "torn.queue"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	q := f.build()
	if q.Unread != 1 || q.Cell.State != model.Partial || !strings.Contains(q.Cell.Reason, "1 queue file(s) unreadable") {
		t.Fatalf("view = %+v", q)
	}
	if len(q.Rows) != 1 || q.Cell.Level() != model.LevelAmber {
		t.Fatalf("the readable line must still be shown: %+v", q)
	}
}

func TestAnOversizedQueueFileIsUnread(t *testing.T) {
	f := newFixture(t)
	big := make([]byte, 65<<10)
	if err := os.WriteFile(filepath.Join(f.st.Dir, "big.queue"), big, 0o600); err != nil {
		t.Fatal(err)
	}
	if q := f.build(); q.Unread != 1 {
		t.Fatalf("view = %+v", q)
	}
}

func TestACorruptLeaseMakesTheHolderUnknownNotAbsent(t *testing.T) {
	f := newFixture(t)
	f.wait(t, "go-agentsync/agentscope", "second")
	if err := os.WriteFile(filepath.Join(f.st.Dir, "torn.lease"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	q := f.build()
	if len(q.Rows) != 1 || q.Rows[0].HolderKnown || q.Rows[0].Level() != model.LevelAmber {
		t.Fatalf("view = %+v", q)
	}
	if q.Cell.State != model.Partial || !strings.Contains(q.Cell.Reason, "holders unknown") {
		t.Fatalf("cell = %+v", q.Cell)
	}
}

func TestBothReasonsAreSaid(t *testing.T) {
	f := newFixture(t)
	f.wait(t, "go-agentsync/agentscope", "second")
	for _, n := range []string{"torn.lease", "torn.queue"} {
		if err := os.WriteFile(filepath.Join(f.st.Dir, n), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r := f.build().Cell.Reason
	if !strings.Contains(r, "unreadable; leases") {
		t.Fatalf("reason = %q", r)
	}
}

func TestSourceAttachesTheViewAndDefaultsApply(t *testing.T) {
	src := Source{Inner: fake{}, Cfg: Config{ClaudeDir: t.TempDir()}}
	snap := src.Snapshot()
	if snap.Queues == nil || !snap.Queues.NeverCreated || snap.Version != 7 {
		t.Fatalf("snapshot = %+v", snap)
	}
}

type fake struct{}

func (fake) Snapshot() model.Snapshot { return model.Snapshot{Version: 7} }

func TestCauseDropsThePathButKeepsOtherErrors(t *testing.T) {
	if got := cause(&fs.PathError{Op: "open", Path: "/secret/dir", Err: errors.New("boom")}); got != "boom" {
		t.Fatalf("cause = %q", got)
	}
	if got := cause(errors.New("plain")); got != "plain" {
		t.Fatalf("cause = %q", got)
	}
}
