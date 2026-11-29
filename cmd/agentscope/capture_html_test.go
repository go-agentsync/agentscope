package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCaptureWritesAPlayerPage(t *testing.T) {
	out := filepath.Join(t.TempDir(), "sub", "diagnose.html") // the extension alone names the format
	msg, err := runCapture(t, "--scenario", "diagnose", "--out", out)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{"<!doctype html>", `<html lang="en">`, `id="pl-seek"`, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1280 720">`, "Content-Security-Policy"} {
		if !strings.Contains(s, want) {
			t.Errorf("player page lacks %q", want)
		}
	}
	if !strings.Contains(msg, "wrote "+out) || !strings.Contains(msg, "a player page") {
		t.Errorf("summary %q", msg)
	}
	// The French scenario's page is French.
	fr := filepath.Join(t.TempDir(), "fr")
	if _, err := runCapture(t, "--scenario", "diagnose-fr", "--format", "html", "--out", fr); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(fr); !strings.Contains(string(b), `<html lang="fr">`) {
		t.Error("diagnose-fr must give a French page")
	}
}

func TestCaptureSVGIsResponsive(t *testing.T) {
	out := filepath.Join(t.TempDir(), "a.svg")
	if _, err := runCapture(t, "--scenario", "theme-lang", "--size", "640x384", "--out", out); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	root := string(b[:strings.IndexByte(string(b), '\n')])
	if root != `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 384">` {
		t.Errorf("root element %q: no width or height, the viewBox alone", root)
	}
}

func TestCaptureHTMLRefusals(t *testing.T) {
	repo := t.TempDir()
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	var err error
	noPanic(t, "a page inside a git work tree", func() { _, err = runCapture(t, "--out", filepath.Join(repo, "x.html")) })
	if err == nil || !strings.Contains(err.Error(), "git work tree") {
		t.Errorf("git tree: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "x.html")); err == nil {
		t.Error("a page was written inside a git work tree")
	}
	noPanic(t, "an unknown scenario", func() {
		_, err = runCapture(t, "--scenario", "nope", "--out", filepath.Join(t.TempDir(), "x.html"))
	})
	if err == nil || !strings.Contains(err.Error(), `unknown scenario "nope"`) {
		t.Errorf("unknown scenario: %v", err)
	}
}
