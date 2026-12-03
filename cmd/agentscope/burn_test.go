package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestParseSince(t *testing.T) {
	for in, want := range map[string]time.Duration{"5h": 5 * time.Hour, "168h": 168 * time.Hour, "7d": 168 * time.Hour, "0.5d": 12 * time.Hour, "90m": 90 * time.Minute} {
		if got, err := parseSince(in); err != nil || got != want {
			t.Errorf("parseSince(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "x", "0h", "-3h", "0d", "-1d", "xd"} {
		if _, err := parseSince(in); err == nil || !strings.Contains(err.Error(), "--since") {
			t.Errorf("parseSince(%q) = %v, want an error naming --since", in, err)
		}
	}
}

// burnFixture is a Claude directory with one session and one sub-agent that
// worked a minute ago, and a refusal followed by its retry.
func burnFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	at := func(s int) string {
		return time.Now().Add(-time.Duration(s) * time.Second).UTC().Format(time.RFC3339Nano)
	}
	asst := func(id string, s int, block string) string {
		return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":%q,"model":"claude-test","content":[%s],"usage":{"input_tokens":3,"cache_creation_input_tokens":1000,"cache_read_input_tokens":20000,"output_tokens":50,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":1000}}}}`, at(s), id, block)
	}
	refusal := fmt.Sprintf(`{"type":"user","timestamp":%q,"message":{"content":[{"type":"tool_result","is_error":true,"content":"PreToolUse:Bash hook error: Refused: a pipeline. it matched x"}]}}`, at(50))
	tool := `{"type":"tool_use","id":"t","name":"Bash","input":{}}`
	main := filepath.Join(dir, "projects", "-x-localhost", "sess-1.jsonl")
	sub := filepath.Join(dir, "projects", "-x-localhost", "sess-1", "subagents", "agent-a1.jsonl")
	for p, body := range map[string]string{
		main: strings.Join([]string{asst("m1", 60, tool), refusal, asst("m2", 40, `{"type":"text","text":"x"}`)}, "\n"),
		sub:  asst("s1", 30, `{"type":"text","text":"x"}`),
		strings.TrimSuffix(sub, ".jsonl") + ".meta.json": `{"agentType":"implementer","description":"Do it"}`,
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func runBurn(args ...string) (string, error) {
	var out bytes.Buffer
	cmd := RootCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(append([]string{"burn"}, args...))
	err := cmd.Execute()
	return out.String(), err
}

func TestBurnText(t *testing.T) {
	claude, cache := burnFixture(t), t.TempDir()
	out, err := runBurn("--claude-dir", claude, "--cache-dir", cache, "--since", "1h")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"3 turns", "1 sub-agents started", "TOP 2 CONSUMERS", "agent implementer Do it", "retry after a gate refusal", "guard-bash", "0 from cache"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(cache, "burn.json")); err != nil {
		t.Fatalf("no cache kept: %v", err)
	}
	out, err = runBurn("--claude-dir", claude, "--cache-dir", cache, "--since", "1h", "--top", "1")
	if err != nil || !strings.Contains(out, "(2 from cache") || !strings.Contains(out, "TOP 1 CONSUMERS") {
		t.Fatalf("second run: %v\n%s", err, out)
	}
	out, err = runBurn("--claude-dir", claude, "--no-cache", "--since", "1d")
	if err != nil || !strings.Contains(out, "0 from cache") {
		t.Fatalf("no-cache run: %v\n%s", err, out)
	}
}

func TestBurnDefaultCacheDir(t *testing.T) {
	base := t.TempDir()
	old := userCacheDir
	defer func() { userCacheDir = old }()
	userCacheDir = func() (string, error) { return base, nil }
	if _, err := runBurn("--claude-dir", burnFixture(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(base, "agentscope", "burn.json")); err != nil {
		t.Fatalf("the cache goes under the user cache directory: %v", err)
	}
}

func TestBurnJSON(t *testing.T) {
	out, err := runBurn("--claude-dir", burnFixture(t), "--no-cache", "--json", "--top", "1")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Total     struct{ Turns int }
		Consumers []map[string]any
		Classes   []struct {
			Name  string
			Turns int
		}
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got.Total.Turns != 3 || len(got.Consumers) != 1 || len(got.Classes) != 6 || got.Classes[0].Turns != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestBurnErrors(t *testing.T) {
	claude := burnFixture(t)
	for _, args := range [][]string{{"--since", "soon"}, {"--top", "0"}, {"extra"}} {
		if _, err := runBurn(append([]string{"--claude-dir", claude, "--no-cache"}, args...)...); err == nil {
			t.Errorf("%v: want an error", args)
		}
	}
	old := userCacheDir
	defer func() { userCacheDir = old }()
	userCacheDir = func() (string, error) { return "", errors.New("no cache dir") }
	if _, err := runBurn("--claude-dir", claude); err == nil {
		t.Error("no user cache directory is an error unless --cache-dir or --no-cache is given")
	}
	if _, err := runBurn("--claude-dir", claude, "--no-cache"); err != nil {
		t.Error(err)
	}
}

func TestBurnDefaultClaudeDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	out, err := runBurn("--no-cache")
	if err != nil || !strings.Contains(out, "0 turns") {
		t.Fatalf("an empty ~/.claude is a report of nothing: %v\n%s", err, out)
	}
	if runtime.GOOS == "windows" {
		return
	}
	t.Setenv("HOME", "")
	if _, err := runBurn("--no-cache"); err == nil {
		t.Fatal("no home directory is an error")
	}
}
