//go:build unix

package bgtask

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestStatRefusesAFifoWithoutBlockingOnIt(t *testing.T) {
	d, root, _ := newDir(t)
	p := filepath.Join(root, "proj", "ses", "tasks", "pipe.output")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Skip("no fifo:", err)
	}
	done := make(chan bool, 1)
	go func() { _, ok := d.Stat("proj", "ses", "pipe"); done <- ok }()
	select {
	case ok := <-done:
		if ok || d.Refused() != 1 {
			t.Fatalf("fifo read: ok %v refused %d", ok, d.Refused())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Stat blocked on a FIFO")
	}
}
