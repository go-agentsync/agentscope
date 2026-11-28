package collect

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/go-agentsync/agentscope/names"
)

func peerFile(f *fixture, pid int, id, name, sock string) {
	writeFile(f.t, filepath.Join(f.claude, "sessions", strconv.Itoa(pid)+".json"),
		`{"pid":`+strconv.Itoa(pid)+`,"sessionId":"`+id+`","name":"`+name+`","nameSource":"auto","messagingSocketPath":"`+sock+`","status":"busy","updatedAt":1}`)
}

func TestSnapshotCarriesTheReachableName(t *testing.T) {
	old := names.SocketLive
	names.SocketLive = func(p string) bool { return p != "/dead.sock" }
	t.Cleanup(func() { names.SocketLive = old })

	f := newFixture(t)
	peerFile(f, 1, sidA, "claimward", "/a.sock") // title is "Title A": the name is NOT it
	peerFile(f, 2, sidB, "twin", "/b.sock")
	peerFile(f, 3, "ffffffff-6666-4666-8666-666666666666", "twin", "/c.sock")
	peerFile(f, 4, sidC, "ghost", "/dead.sock") // socket gone
	snap := New(f.options()).Snapshot()

	got := map[string]string{}
	for _, s := range snap.Sessions {
		got[s.ID] = s.Reach.String()
	}
	if got[sidA] != "claimward" {
		t.Errorf("A: %q", got[sidA])
	}
	if got[sidB] != "twin [bbbbbb]" {
		t.Errorf("B: %q", got[sidB])
	}
	if got[sidC] != "(unresolved)" {
		t.Errorf("C: a dead socket must be unresolved, got %q", got[sidC])
	}
}

// A registry that is not a directory is not "no sessions": it is said.
func TestARegistryThatCannotBeListedIsAnAnomaly(t *testing.T) {
	f := newFixture(t)
	dir := filepath.Join(f.claude, "sessions")
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	writeFile(f.t, dir, "not a directory")
	snap := New(f.options()).Snapshot()
	found := false
	for _, a := range snap.Anomalies {
		if a.Kind == "unreadable file" && filepath.Base(a.Subject) == "sessions" {
			found = true
		}
	}
	if !found {
		t.Fatalf("anomalies %+v", snap.Anomalies)
	}
}

func TestUnreadableRegistryIsAnAnomalyNotSilence(t *testing.T) {
	f := newFixture(t)
	writeFile(f.t, filepath.Join(f.claude, "sessions", "9.json"), `{broken`)
	snap := New(f.options()).Snapshot()
	found := false
	for _, a := range snap.Anomalies {
		if a.Kind == "unreadable file" && filepath.Base(a.Subject) == "sessions" {
			found = true
		}
	}
	if !found {
		t.Fatalf("anomalies %+v", snap.Anomalies)
	}
	for _, s := range snap.Sessions {
		if s.Reach.Resolved {
			t.Fatalf("nothing resolves from a broken registry: %+v", s)
		}
	}
}
