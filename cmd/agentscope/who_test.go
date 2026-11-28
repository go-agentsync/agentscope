package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-agentsync/agentscope/who"
	"github.com/go-agentsync/agentscope/wire"
)

func whoArgs(claude string, rest ...string) []string {
	return append([]string{"who", "--claude-dir", claude, "--localhost-root", "", "--github-root", ""}, rest...)
}

// The hub's Who is the command's Who: an empty snapshot finds nothing.
func TestTheHubsWhoIsTheCommandsWho(t *testing.T) {
	_, err := whoFor(t.TempDir())(model.Snapshot{}, "o/r")
	if !errors.Is(err, who.ErrNotFound) && !errors.Is(err, who.ErrUnreadable) {
		t.Fatalf("an empty snapshot gave %v", err)
	}
}

func TestWhoAnswersAndExitsZero(t *testing.T) {
	claude := tree(t)
	out, _, err := run(t, whoArgs(claude, "o/r")...)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"holds", "o/r", "aaaaaaaa", "to=", "a note"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	out, _, err = run(t, whoArgs(claude, "aaaaaa", "--json")...)
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		Kind    string
		Parties []struct{ Role, Session string }
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || res.Kind != "session" || len(res.Parties) != 1 || res.Parties[0].Role != "holder" {
		t.Fatalf("%v %s", err, out)
	}
}

func TestWhoExitCodes(t *testing.T) {
	claude := tree(t)
	// Nothing for that resource: 3, with a message that says the stores were read.
	_, errOut, err := run(t, whoArgs(claude, "nobody/here")...)
	if exitCode(err) != 3 || !strings.Contains(errOut, "stores were read") {
		t.Errorf("not found: code %d, %v, %q", exitCode(err), err, errOut)
	}
	// A locks directory that cannot be read: 2, never "nobody".
	broken := tree(t)
	locks := filepath.Join(broken, "agentsync", "locks")
	if err := os.RemoveAll(locks); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(locks, []byte("x"), 0o644); err != nil { // a file where the directory belongs
		t.Fatal(err)
	}
	_, _, err = run(t, whoArgs(broken, "o/r")...)
	if exitCode(err) != 2 {
		t.Errorf("unreadable: code %d, %v", exitCode(err), err)
	}
	// A query that is neither: 1.
	_, _, err = run(t, whoArgs(claude, "zzz")...)
	if exitCode(err) != 1 || err == nil {
		t.Errorf("bad query: code %d, %v", exitCode(err), err)
	}
	// Bad flags.
	if _, _, err = run(t, whoArgs(claude, "o/r", "--active", "0")...); err == nil {
		t.Error("--active 0 accepted")
	}
	if _, _, err = run(t, "who"); err == nil {
		t.Error("no argument accepted")
	}
	// A server that cannot be dialled: 2.
	_, _, err = run(t, whoArgs(claude, "o/r", "--server", "ws://127.0.0.1:1/grpc")...)
	if exitCode(err) != 2 {
		t.Errorf("server down: code %d, %v", exitCode(err), err)
	}
	old := dialScope
	defer func() { dialScope = old }()
	dialScope = func(string) (*wire.Client, error) { return nil, errors.New("cannot dial") }
	_, _, err = run(t, whoArgs(claude, "o/r", "--server", "ws://x/grpc")...)
	if exitCode(err) != 2 || !errors.Is(err, who.ErrUnreadable) {
		t.Errorf("a server that cannot be dialled: code %d, %v", exitCode(err), err)
	}
	dialScope = old
	_, _, err = run(t, whoArgs(claude, "o/r", "--server", "http://x")...)
	if exitCode(err) != 2 {
		t.Errorf("a server URL that cannot be dialled: code %d, %v", exitCode(err), err)
	}
	_, _, err = run(t, whoArgs(claude, "o/r", "--server", "")...)
	if err != nil {
		t.Errorf("%v", err)
	}
	if exitCode(errors.New("plain")) != 1 {
		t.Error("plain error")
	}
}
