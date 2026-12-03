package bgtask

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newDir(t *testing.T) (*Dir, string, string) {
	t.Helper()
	root, projects := t.TempDir(), t.TempDir()
	return &Dir{Root: root, Projects: projects, Home: "/home/me"}, root, projects
}

func put(t *testing.T, root, name, text string) string {
	t.Helper()
	p := filepath.Join(root, "proj", "ses", "tasks", name+".output")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStatReadsTheLastLineAndTheTimeOfAnOutputFile(t *testing.T) {
	d, root, _ := newDir(t)
	p := put(t, root, "b1", "first\n\nwork in /home/me/x   done\n\n")
	at := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
	o, ok := d.Stat("proj", "ses", "b1")
	if !ok || o.MTime != at.Unix() || o.Last != "work in ~/x done" {
		t.Fatalf("%+v %v", o, ok)
	}
	if d.Refused() != 0 {
		t.Fatal("refused")
	}
}

func TestStatReadsOnlyTheTailOfAHugeFile(t *testing.T) {
	d, root, _ := newDir(t)
	put(t, root, "big", strings.Repeat("x", 3*tailBytes)+"\nthe end")
	o, ok := d.Stat("proj", "ses", "big")
	if !ok || o.Last != "the end" {
		t.Fatalf("%+v", o)
	}
	put(t, root, "one", strings.Repeat("y", 5*tailBytes))
	if o, ok = d.Stat("proj", "ses", "one"); !ok || len(o.Last) == 0 || len(o.Last) > MaxText+3 {
		t.Fatalf("%d", len(o.Last))
	}
	put(t, root, "empty", "")
	if o, ok = d.Stat("proj", "ses", "empty"); !ok || o.Last != "" {
		t.Fatalf("%+v", o)
	}
}

func TestStatKeepsTheTimeWhenTheEndOfTheFileCannotBeRead(t *testing.T) {
	d, root, _ := newDir(t)
	put(t, root, "b1", "some output\n")
	old := readTail
	t.Cleanup(func() { readTail = old })
	readTail = func(f *os.File, buf []byte, off int64) (int, error) {
		n, _ := f.ReadAt(buf, off)
		return n, errors.New("input/output error")
	}
	o, ok := d.Stat("proj", "ses", "b1")
	if !ok || o.MTime == 0 || o.Last != "" {
		t.Fatalf("a failed read must leave no text: %+v %v", o, ok)
	}
	// End of file is the normal way a short file ends, and its text is kept.
	readTail = func(f *os.File, buf []byte, off int64) (int, error) {
		n, _ := f.ReadAt(buf, off)
		return n, io.EOF
	}
	if o, ok = d.Stat("proj", "ses", "b1"); !ok || o.Last != "some output" {
		t.Fatalf("%+v %v", o, ok)
	}
}

func TestStatRedactsASecretInTheLastLine(t *testing.T) {
	d, root, _ := newDir(t)
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	put(t, root, "s", "token="+secret+"\n")
	o, _ := d.Stat("proj", "ses", "s")
	if strings.Contains(o.Last, secret) || o.Last == "" {
		t.Fatalf("%q", o.Last)
	}
}

// mustNotPanic turns a panic into a failed assertion: a guard whose removal only
// crashes the suite is held by luck, not by a test.
func mustNotPanic(t *testing.T, what string, f func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("%s panicked: %v", what, r)
		}
	}()
	f()
}

func TestStatAnswersNothingForAMissingFileWithoutRefusingIt(t *testing.T) {
	d, root, _ := newDir(t)
	mustNotPanic(t, "a missing file", func() {
		if _, ok := d.Stat("proj", "ses", "nope"); ok {
			t.Error("ok")
		}
	})
	if err := os.MkdirAll(filepath.Join(root, "proj", "ses", "tasks"), 0o700); err != nil {
		t.Fatal(err)
	}
	mustNotPanic(t, "a missing file in an existing directory", func() {
		if _, ok := d.Stat("proj", "ses", "nope"); ok || d.Refused() != 0 {
			t.Error("a missing file is not a refusal")
		}
	})
}

func TestStatOfANilDirOrOneWithoutARootReadsNothing(t *testing.T) {
	var nilDir *Dir
	mustNotPanic(t, "a nil Dir", func() {
		if _, ok := nilDir.Stat("a", "b", "c"); ok {
			t.Error("nil dir")
		}
	})
	// With no root the path would be relative to the working directory, where a file
	// of that name exists: it must not be read.
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(filepath.Join("proj", "ses", "tasks"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("proj", "ses", "tasks", "b1.output"), []byte("relative\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if o, ok := (&Dir{}).Stat("proj", "ses", "b1"); ok || o.Last != "" {
		t.Fatalf("read a file with no root: %+v", o)
	}
}

func TestStatRefusesWhatIsNotAPlainName(t *testing.T) {
	d, root, _ := newDir(t)
	put(t, root, "b1", "x")
	n := 0
	for _, c := range [][3]string{
		{"..", "ses", "b1"}, {"proj", "..", "b1"}, {"pro/j", "ses", "b1"}, {"proj", "se s", "b1"},
		{"proj", "ses", "../b1"}, {"proj", "ses", "B1"}, {"proj", "ses", ""}, {"", "ses", "b1"}, {"proj", "", "b1"},
		{"proj", "ses", "b1.x"}, {"proj", "ses", "b-1"},
	} {
		n++
		if _, ok := d.Stat(c[0], c[1], c[2]); ok {
			t.Errorf("%v accepted", c)
		}
	}
	if d.Refused() != n {
		t.Fatalf("%d refused of %d", d.Refused(), n)
	}
}

func TestStatFollowsALinkOnlyIntoTheTranscriptTree(t *testing.T) {
	d, root, projects := newDir(t)
	transcript := filepath.Join(projects, "agent-1.jsonl")
	if err := os.WriteFile(transcript, []byte("{\"a\":1}\nlast transcript line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "proj", "ses", "tasks"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "proj", "ses", "tasks", "a1.output")
	if err := os.Symlink(transcript, link); err != nil {
		t.Fatal(err)
	}
	o, ok := d.Stat("proj", "ses", "a1")
	if !ok || o.Last != "last transcript line" || d.Refused() != 0 {
		t.Fatalf("%+v %v refused %d", o, ok, d.Refused())
	}
	outside := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(outside, []byte("password\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "proj", "ses", "tasks", "evil.output")); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.Stat("proj", "ses", "evil"); ok || d.Refused() != 1 {
		t.Fatalf("link out of the tree: ok %v refused %d", ok, d.Refused())
	}
	// A dangling link, and a link to the projects directory itself, are refused.
	if err := os.Symlink(filepath.Join(projects, "missing"), filepath.Join(root, "proj", "ses", "tasks", "dang.output")); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.Stat("proj", "ses", "dang"); ok || d.Refused() != 2 {
		t.Fatalf("dangling: refused %d", d.Refused())
	}
	if err := os.Symlink(projects, filepath.Join(root, "proj", "ses", "tasks", "dir.output")); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.Stat("proj", "ses", "dir"); ok || d.Refused() != 3 {
		t.Fatalf("directory link: refused %d", d.Refused())
	}
	// A link when no Projects directory is known resolves nowhere.
	d2 := &Dir{Root: root}
	if _, ok := d2.Stat("proj", "ses", "a1"); ok || d2.Refused() != 1 {
		t.Fatal("link with no projects")
	}
}

func TestStatRefusesAnythingThatIsNotARegularFile(t *testing.T) {
	d, root, _ := newDir(t)
	if err := os.MkdirAll(filepath.Join(root, "proj", "ses", "tasks", "dir.output"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.Stat("proj", "ses", "dir"); ok || d.Refused() != 1 {
		t.Fatalf("directory: refused %d", d.Refused())
	}
}

func TestStatAnswersNothingWhenTheFileVanishesBeforeItIsOpened(t *testing.T) {
	d, root, _ := newDir(t)
	put(t, root, "b1", "x\n")
	old := statFile
	t.Cleanup(func() { statFile = old })
	statFile = func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }
	mustNotPanic(t, "a file that vanished", func() {
		if _, ok := d.Stat("proj", "ses", "b1"); ok || d.Refused() != 0 {
			t.Errorf("a vanished file is not a read, nor a refusal (%d)", d.Refused())
		}
	})
}

func TestStatDoesNotReadAFileItCannotOpen(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root opens anything")
	}
	d, root, _ := newDir(t)
	p := put(t, root, "locked", "x")
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.Stat("proj", "ses", "locked"); ok || d.Refused() != 0 {
		t.Fatalf("read a file with no permission, or called it a refusal (%d)", d.Refused())
	}
}

func TestDefaultRootIsTheUsersClaudeTempDirectory(t *testing.T) {
	if r := DefaultRoot(); !strings.HasPrefix(r, "/private/tmp/claude-") {
		t.Fatal(r)
	}
}

func TestLastLine(t *testing.T) {
	for in, want := range map[string]string{"": "", "\n\n": "", "a": "a", "a\nb\n\n": "b", "a\n  \n b  \n": "b"} {
		if got := lastLine(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
