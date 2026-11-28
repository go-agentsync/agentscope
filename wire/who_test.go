package wire

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-agentsync/agentscope/who"
)

// fixed answers Who, so the handlers' generic tests can call every method.
func (fixed) Who(context.Context, string) (who.Result, error) { return who.Result{}, nil }

// scopeOnly hides the Who method: a Scope that is not a Whoer.
type scopeOnly struct{ Scope }

// The Who call reaches the hub's function with the query and the latest
// snapshot, and each refusal comes back as its own who error.
func TestClientWhoRoundTripsAnswersAndRefusals(t *testing.T) {
	h := NewHub(&src{}, time.Hour, time.Hour)
	h.Collect()
	var gotQuery string
	var gotSessions int
	h.SetWho(func(snap model.Snapshot, q string) (who.Result, error) {
		gotQuery, gotSessions = q, len(snap.Sessions)
		switch q {
		case "none/x":
			return who.Result{}, who.ErrNotFound
		case "bad":
			return who.Result{}, who.ErrBadQuery
		case "boom/x":
			return who.Result{}, errors.New("disk")
		}
		return who.Result{Query: q, Kind: "resource", Parties: []who.Party{{Role: who.RoleHolder, Session: "s", Short: "s"}}}, nil
	})
	c, err := Dial(serveFixed(t, h))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	res, err := c.Who(ctx, "o/r")
	if err != nil || res.Query != "o/r" || len(res.Parties) != 1 || res.Parties[0].Role != who.RoleHolder {
		t.Fatalf("%v %+v", err, res)
	}
	if gotQuery != "o/r" || gotSessions != 0 {
		t.Errorf("the function saw %q with %d sessions", gotQuery, gotSessions)
	}
	for q, want := range map[string]error{"none/x": who.ErrNotFound, "bad": who.ErrBadQuery, "boom/x": who.ErrUnreadable} {
		if _, err := c.Who(ctx, q); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", q, err, want)
		}
		if _, err := c.Who(ctx, q); errors.Is(err, who.ErrNotFound) && want != who.ErrNotFound {
			t.Errorf("%q read as nobody: %v", q, err)
		}
	}
}

// A scope that cannot answer Who, and a hub with no function, are unreadable,
// never "nobody".
func TestWhoUnimplementedAndUnsetAreUnreadable(t *testing.T) {
	c, err := Dial(serveFixed(t, scopeOnly{fixed{snaps: []model.Snapshot{{Version: model.Version}}}}))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.Who(ctx, "o/r"); !errors.Is(err, who.ErrUnreadable) || errors.Is(err, who.ErrNotFound) {
		t.Errorf("unimplemented: %v", err)
	}

	h := NewHub(&src{}, time.Hour, time.Hour)
	if _, err := h.Who(ctx, "o/r"); err == nil {
		t.Error("a hub with no function answered")
	}
	// Without a collected snapshot the hub takes one itself.
	called := false
	h.SetWho(func(snap model.Snapshot, _ string) (who.Result, error) {
		called = snap.Version == 1
		return who.Result{}, nil
	})
	if _, err := h.Who(ctx, "o/r"); err != nil || !called {
		t.Errorf("%v %v", err, called)
	}
}
