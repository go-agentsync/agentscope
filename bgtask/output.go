package bgtask

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
)

// tailBytes is how much of the end of an output file is read.
const tailBytes = 4 << 10

var (
	reName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	reID   = regexp.MustCompile(`^[a-z0-9]+$`)
)

// Dir reads the output files of the tasks: Root/<project>/<session>/tasks/<id>.output
// (Claude Code keeps them under /private/tmp/claude-<uid>, where they are
// volatile). It reads the end of a file, signals no process, and refuses a name
// that is not a plain name and a link that does not resolve under Projects (the
// transcript tree: a sub-agent's output file is a link to its transcript).
type Dir struct {
	Root     string
	Projects string
	Home     string

	refused atomic.Int64
}

// DefaultRoot is where Claude Code keeps the task output files of the user.
func DefaultRoot() string { return fmt.Sprintf("/private/tmp/claude-%d", os.Getuid()) }

// Refused is how many output files were refused (a bad name, a link out of the
// transcript tree, not a regular file) since the Dir was made.
func (d *Dir) Refused() int { return int(d.refused.Load()) }

// Stat reads one task's output file: ok is false when there is none or it was
// refused.
func (d *Dir) Stat(proj, session, id string) (Output, bool) {
	if d == nil || d.Root == "" {
		return Output{}, false
	}
	if !reName.MatchString(proj) || !reName.MatchString(session) || !reID.MatchString(id) || proj == ".." || session == ".." {
		d.refused.Add(1)
		return Output{}, false
	}
	p := filepath.Join(d.Root, proj, session, "tasks", id+".output")
	li, err := os.Lstat(p)
	if err != nil {
		return Output{}, false
	}
	if li.Mode()&os.ModeSymlink != 0 && !d.under(p) {
		d.refused.Add(1)
		return Output{}, false
	}
	// Open of a FIFO blocks until a writer comes: look at what the name resolves to
	// before opening it.
	if si, err := os.Stat(p); err != nil || !si.Mode().IsRegular() {
		if err == nil {
			d.refused.Add(1)
		}
		return Output{}, false
	}
	f, err := os.Open(p)
	if err != nil {
		return Output{}, false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		d.refused.Add(1)
		return Output{}, false
	}
	o := Output{MTime: fi.ModTime().Unix()}
	off := max(fi.Size()-tailBytes, 0)
	buf := make([]byte, min(fi.Size(), tailBytes))
	n, err := readTail(f, buf, off)
	if err != nil && err != io.EOF { // the file is there and changed, but its end could not be read
		return o, true
	}
	o.Last = Clip(lastLine(string(buf[:n])), d.Home, MaxText)
	return o, true
}

// readTail reads the end of an output file; a test replaces it to force a read
// error, which a regular file does not give.
var readTail = func(f *os.File, buf []byte, off int64) (int, error) { return f.ReadAt(buf, off) }

// under reports whether the link p resolves to a file under Projects.
func (d *Dir) under(p string) bool {
	root, _ := filepath.EvalSymlinks(d.Projects)
	target, _ := filepath.EvalSymlinks(p)
	rel, err := filepath.Rel(root, target)
	return root != "" && target != "" && err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// lastLine is the last line of s that has text.
func lastLine(s string) string {
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(lines[i]); t != "" {
			return t
		}
	}
	return ""
}
