package who

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-agentsync/agentscope/names"
	"github.com/go-agentsync/agentsync/lease"
)

const (
	holderID = "d7c789b4-0000-4000-8000-000000000001"
	q1       = "6899659a-0000-4000-8000-000000000002"
	q2       = "33aa3e72-0000-4000-8000-000000000003"
	idleID   = "cccccccc-0000-4000-8000-000000000004"
)

var t0 = time.Date(2026, 11, 28, 22, 0, 0, 0, time.UTC)

type env struct {
	dir  string
	now  time.Time
	snap model.Snapshot
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{dir: t.TempDir(), now: t0}
	st := e.store()
	if err := os.MkdirAll(st.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Acquire("go-fleettools/fleettools", holderID, "renew", time.Hour); err != nil {
		t.Fatal(err)
	}
	e.now = t0.Add(time.Minute)
	if _, err := st.Wait("go-fleettools/fleettools", q1, e.now.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	e.now = t0.Add(2 * time.Minute)
	if _, err := st.Wait("go-fleettools/fleettools", q2, e.now.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	e.now = t0.Add(3 * time.Minute)
	e.snap = model.Snapshot{Sessions: []model.Session{
		{ID: holderID, Short: "d7c789b4", HasTranscript: true, Active: false, Title: "renew",
			Agents: []model.Agent{{ID: "a"}, {ID: "b"}}, Reach: names.Reach{Resolved: true, Name: "claimward", Reachable: "claimward"}},
		{ID: q1, Short: "6899659a", HasTranscript: true, Active: true, Title: "queued one"},
		{ID: q2, Short: "33aa3e72", HasTranscript: false},
		{ID: idleID, Short: "cccccccc", HasTranscript: true},
	}}
	return e
}

func (e *env) store() lease.Store {
	return lease.Store{Dir: filepath.Join(e.dir, "agentsync", "locks"), Now: func() time.Time { return e.now }, Idle: DefaultIdle}
}

func TestWhoResourceHolderAndFIFOQueue(t *testing.T) {
	e := newEnv(t)
	r, err := Ask(e.snap, e.dir, "go-fleettools/fleettools", e.now)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Parties) != 3 {
		t.Fatalf("%+v", r.Parties)
	}
	h, a, b := r.Parties[0], r.Parties[1], r.Parties[2]
	if h.Role != RoleHolder || h.Short != "d7c789b4" || h.Note != "renew" || h.SubAgents != 2 || h.Reach.Reachable != "claimward" || h.State != "idle" || h.Takeable {
		t.Errorf("holder %+v", h)
	}
	if a.Short != "6899659a" || a.Position != 1 || a.State != "active" || a.Reach.Resolved || a.Role != RoleQueued {
		t.Errorf("first in line %+v", a)
	}
	if b.Short != "33aa3e72" || b.Position != 2 || b.State != "no-transcript" {
		t.Errorf("second in line %+v", b)
	}
	var out bytes.Buffer
	Render(&out, r)
	for _, want := range []string{"holds", "to=claimward", "queued", "#1", "#2", "to=(unresolved)", `"renew"`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
}

func TestWhoTakeableHolder(t *testing.T) {
	e := newEnv(t)
	e.now = t0.Add(40 * time.Minute) // idle past the 15 minute limit, lease not expired
	r, err := Ask(e.snap, e.dir, "go-fleettools/fleettools", e.now)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Parties[0].Takeable {
		t.Fatalf("%+v", r.Parties[0])
	}
	var out bytes.Buffer
	Render(&out, r)
	if !strings.Contains(out.String(), "TAKEABLE") {
		t.Fatal(out.String())
	}
}

func TestWhoSessionPrefix(t *testing.T) {
	e := newEnv(t)
	r, err := Ask(e.snap, e.dir, "d7c7", e.now)
	if err != nil || len(r.Parties) != 1 || r.Parties[0].Role != RoleHolder || r.Parties[0].Resource != "go-fleettools/fleettools" {
		t.Fatal(err, r)
	}
	r, err = Ask(e.snap, e.dir, "33AA3E72", e.now)
	if err != nil || len(r.Parties) != 1 || r.Parties[0].Role != RoleQueued || r.Parties[0].Position != 2 {
		t.Fatal(err, r)
	}
	r, err = Ask(e.snap, e.dir, "cccc", e.now)
	if err != nil || len(r.Parties) != 1 || r.Parties[0].Role != RoleSession {
		t.Fatal(err, r)
	}
	var out bytes.Buffer
	Render(&out, r)
	if !strings.Contains(out.String(), "session") {
		t.Fatal(out.String())
	}
}

func TestWhoNotFoundIsOnlyACleanEmptyRead(t *testing.T) {
	e := newEnv(t)
	if _, err := Ask(e.snap, e.dir, "go-nobody/nothing", e.now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("resource: %v", err)
	}
	if _, err := Ask(e.snap, e.dir, "eeee", e.now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session: %v", err)
	}
}

func TestWhoExpiredLeaseIsNobody(t *testing.T) {
	e := newEnv(t)
	e.now = t0.Add(3 * time.Hour)
	if _, err := Ask(e.snap, e.dir, "go-fleettools/fleettools", e.now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("%v", err)
	}
}

func TestWhoUnreadableIsNeverNobody(t *testing.T) {
	e := newEnv(t)
	for _, q := range []string{"go-fleettools/fleettools", "d7c7"} {
		_, err := Ask(e.snap, t.TempDir(), q, e.now) // no agentsync/locks at all
		if q == "d7c7" {
			// List treats a missing store as empty; the session is then found idle.
			if err != nil && !errors.Is(err, ErrNotFound) {
				t.Fatal(err)
			}
			continue
		}
		if !errors.Is(err, ErrUnreadable) || errors.Is(err, ErrNotFound) {
			t.Fatalf("%s: %v", q, err)
		}
	}
	// A torn lease file may be the holder: no answer.
	locks := filepath.Join(e.dir, "agentsync", "locks")
	if err := os.WriteFile(filepath.Join(locks, "torn.lease"), []byte("{torn"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Ask(e.snap, e.dir, "go-fleettools/fleettools", e.now); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("a torn lease: %v", err)
	}
}

// A queue that cannot be read, and a torn lease met by a session query, are no
// answer, never "nobody".
func TestWhoUnreadableQueueAndSessionQuery(t *testing.T) {
	e := newEnv(t)
	locks := filepath.Join(e.dir, "agentsync", "locks")
	if err := os.Mkdir(filepath.Join(locks, "x_y.queue"), 0o755); err != nil { // a directory where the queue file belongs
		t.Fatal(err)
	}
	if _, err := Ask(e.snap, e.dir, "x/y", e.now); !errors.Is(err, ErrUnreadable) || errors.Is(err, ErrNotFound) {
		t.Fatalf("an unreadable queue: %v", err)
	}
	bad := t.TempDir()
	if err := os.MkdirAll(filepath.Join(bad, "agentsync"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "agentsync", "locks"), []byte("x"), 0o644); err != nil { // a file where the directory belongs
		t.Fatal(err)
	}
	if _, err := Ask(e.snap, bad, "d7c7", e.now); !errors.Is(err, ErrUnreadable) || errors.Is(err, ErrNotFound) {
		t.Fatalf("an unreadable store in a session query: %v", err)
	}
}

func TestWhoQueryIsBounded(t *testing.T) {
	e := newEnv(t)
	if _, err := Ask(e.snap, e.dir, "o/"+strings.Repeat("a", maxQuery), e.now); !errors.Is(err, ErrBadQuery) {
		t.Fatalf("an over-long query: %v", err)
	}
	// Exactly at the bound it is still asked (and finds nothing).
	if _, err := Ask(e.snap, e.dir, "o/"+strings.Repeat("a", maxQuery-2), e.now); errors.Is(err, ErrBadQuery) {
		t.Fatalf("a query at the bound was refused: %v", err)
	}
}

func TestWhoBadQuery(t *testing.T) {
	e := newEnv(t)
	for _, q := range []string{"", "xyz", "abc", "not a query"} {
		if _, err := Ask(e.snap, e.dir, q, e.now); !errors.Is(err, ErrBadQuery) {
			t.Errorf("%q: %v", q, err)
		}
	}
}
