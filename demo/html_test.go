package demo

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-widgets/svg"
)

func TestRenderHTMLRefusals(t *testing.T) {
	if _, err := RenderHTML("no-such-scenario", Options{}); err == nil {
		t.Error("an unknown scenario must be refused")
	}
	if _, err := WriteHTML("no-such-scenario", filepath.Join(t.TempDir(), "a.html"), Options{}); err == nil {
		t.Error("an unknown scenario must be refused")
	}
	boom := errors.New("boom")
	old := playerPage
	playerPage = func([]byte, svg.PlayerOptions) ([]byte, error) { return nil, boom }
	defer func() { playerPage = old }()
	if _, err := RenderHTML("theme-lang", Options{}); !errors.Is(err, boom) {
		t.Errorf("a player failure must reach the caller: %v", err)
	}
}

func TestHTMLPageLanguageFollowsTheCapture(t *testing.T) {
	for n, want := range map[string]string{"diagnose": `<html lang="en">`, "diagnose-fr": `<html lang="fr">`} {
		h, err := RenderHTML(n, Options{})
		if err != nil || !strings.Contains(string(h.Bytes), want) {
			t.Errorf("%s: %v", n, err)
		}
	}
}

func TestWriteHTMLWritesAndRefusesAGitTree(t *testing.T) {
	out := filepath.Join(t.TempDir(), "sub", "a.html")
	h, err := WriteHTML("theme-lang", out, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(out); err != nil || string(b) != string(h.Bytes) {
		t.Errorf("file differs from the page: %v", err)
	}
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteHTML("theme-lang", filepath.Join(repo, "a.html"), Options{}); err == nil || !strings.Contains(err.Error(), "git work tree") {
		t.Errorf("git tree: %v", err)
	}
}

func TestWriteHTMLReportsAnUnwritableTarget(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The directory step fails first and returns no page; a dropped check would
	// fall through to the file write and hand the page back with its error.
	if h, err := WriteHTML("theme-lang", filepath.Join(blocker, "a.html"), Options{}); err == nil || h != nil {
		t.Errorf("a directory that is a file must fail with no page: %v, %v", h != nil, err)
	}
}
