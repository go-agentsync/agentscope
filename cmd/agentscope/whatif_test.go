package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func runWhatif(args ...string) (string, error) {
	var out bytes.Buffer
	cmd := RootCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(append([]string{"whatif"}, args...))
	err := cmd.Execute()
	return out.String(), err
}

func TestWhatif(t *testing.T) {
	claude := burnFixture(t)
	out, err := runWhatif("--claude-dir", claude, "--since", "1h")
	if err != nil || !strings.Contains(out, "3 turns") {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err = runWhatif("--claude-dir", claude, "--since", "1h", "--json")
	var got struct{ Total struct{ Turns int } }
	if err != nil || json.Unmarshal([]byte(out), &got) != nil || got.Total.Turns != 3 {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, args := range [][]string{{"--since", "soon"}, {"--workers", "0"}, {"extra"}} {
		if _, err := runWhatif(append([]string{"--claude-dir", claude}, args...)...); err == nil {
			t.Errorf("%v: want an error", args)
		}
	}
}

func TestWhatifDefaultClaudeDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	out, err := runWhatif()
	if err != nil || !strings.Contains(out, "0 turns") {
		t.Fatalf("%v\n%s", err, out)
	}
	// With no home there is no default: an error, never "0 turns" read from here.
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	if out, err := runWhatif(); err == nil {
		t.Fatalf("no home directory: want an error\n%s", out)
	}
}
