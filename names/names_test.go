package names

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	sd := filepath.Join(dir, "sessions")
	if err := os.MkdirAll(sd, 0o755); err != nil {
		t.Fatal(err)
	}
	for n, c := range files {
		if err := os.WriteFile(filepath.Join(sd, n), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func live(t *testing.T, alive ...string) {
	t.Helper()
	old := SocketLive
	SocketLive = func(p string) bool {
		for _, a := range alive {
			if a == p {
				return true
			}
		}
		return false
	}
	t.Cleanup(func() { SocketLive = old })
}

const (
	claimward = "d7c789b4-1111-2222-3333-444444444444"
	w1        = "aaaaaaaa-1111-2222-3333-444444444444"
	w2        = "bbbbbbbb-1111-2222-3333-444444444444"
)

func entry(pid, id, name, sock string) string {
	return `{"pid":` + pid + `,"sessionId":"` + id + `","name":"` + name + `","nameSource":"auto","messagingSocketPath":"` + sock + `","status":"idle","updatedAt":5}`
}

func TestResolveUniqueName(t *testing.T) {
	dir := fixture(t, map[string]string{"1.json": entry("1", claimward, "claimward", "/s/1.sock")})
	live(t, "/s/1.sock")
	r, err := Lookup(dir, claimward)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Resolved || r.Reachable != "claimward" || r.Ref != "" || r.Status != "idle" || r.String() != "claimward" {
		t.Fatalf("%+v", r)
	}
}

func TestDuplicateNamesGetARef(t *testing.T) {
	dir := fixture(t, map[string]string{
		"1.json": entry("1", w1, "go-widgets", "/s/1.sock"),
		"2.json": entry("2", w2, "go-widgets", "/s/2.sock"),
	})
	live(t, "/s/1.sock", "/s/2.sock")
	peers, skipped, err := ReadPeers(dir)
	if err != nil || skipped != 0 {
		t.Fatal(err, skipped)
	}
	ix := NewIndex(peers)
	if got := ix.Reach(w1).Reachable; got != "go-widgets [aaaaaa]" {
		t.Fatal(got)
	}
	if got := ix.Reach(w2).Reachable; got != "go-widgets [bbbbbb]" {
		t.Fatal(got)
	}
	if got := ix.Sessions(); len(got) != 2 || got[0] != w1 {
		t.Fatal(got)
	}
}

func TestDeadSocketMakesTheNameUnshared(t *testing.T) {
	dir := fixture(t, map[string]string{
		"1.json": entry("1", w1, "go-widgets", "/s/1.sock"),
		"2.json": entry("2", w2, "go-widgets", "/s/2.sock"),
	})
	live(t, "/s/1.sock") // 2 is gone
	r, _ := Lookup(dir, w1)
	if r.Reachable != "go-widgets" || r.Ref != "" {
		t.Fatalf("%+v", r)
	}
	r, _ = Lookup(dir, w2)
	if r.Resolved || r.Reachable != "" || r.String() != "(unresolved)" {
		t.Fatalf("a dead session must be unresolved: %+v", r)
	}
}

func TestUnresolvedIsNeverGuessed(t *testing.T) {
	dir := fixture(t, map[string]string{
		"1.json":   entry("1", w1, "", "/s/1.sock"), // no name
		"2.json":   entry("2", w2, "x", ""),         // no socket
		"bad.json": "{not json",
		"3.json":   `{"pid":3}`,
		"note.txt": "x",
	})
	live(t, "/s/1.sock")
	peers, skipped, err := ReadPeers(dir)
	if err != nil || skipped != 2 || len(peers) != 2 {
		t.Fatal(err, skipped, len(peers))
	}
	ix := NewIndex(peers)
	for _, id := range []string{w1, w2, claimward} {
		if r := ix.Reach(id); r.Resolved || r.Name != "" {
			t.Fatalf("%s: %+v", id, r)
		}
	}
}

func TestNewestEntryOfASessionWins(t *testing.T) {
	a := strings.Replace(entry("1", w1, "old", "/s/1.sock"), `"updatedAt":5`, `"updatedAt":1`, 1)
	b := strings.Replace(entry("2", w1, "new", "/s/2.sock"), `"updatedAt":5`, `"updatedAt":9`, 1)
	dir := fixture(t, map[string]string{"1.json": a, "2.json": b})
	live(t, "/s/1.sock", "/s/2.sock")
	if r, _ := Lookup(dir, w1); r.Name != "new" {
		t.Fatalf("%+v", r)
	}
}

// A file that exists but cannot be opened is counted, not skipped silently.
func TestAnUnopenableFileIsCounted(t *testing.T) {
	dir := fixture(t, map[string]string{"1.json": entry("1", w1, "x", "/s/1.sock")})
	p := filepath.Join(dir, "sessions", "1.json")
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p, 0o644) })
	if f, err := os.Open(p); err == nil {
		f.Close()
		t.Skip("this user can open a mode 0 file")
	}
	peers, skipped, err := ReadPeers(dir)
	if err != nil || skipped != 1 || len(peers) != 0 {
		t.Fatal(err, skipped, len(peers))
	}
}

// An older entry of a session never displaces the newer one, whatever the order.
func TestAnOlderEntryDoesNotDisplaceTheNewer(t *testing.T) {
	live(t, "/s/1.sock", "/s/2.sock")
	ix := NewIndex([]Peer{
		{SessionID: w1, Name: "new", Socket: "/s/2.sock", UpdatedAt: 9},
		{SessionID: w1, Name: "old", Socket: "/s/1.sock", UpdatedAt: 1},
	})
	if r := ix.Reach(w1); r.Name != "new" {
		t.Fatalf("%+v", r)
	}
}

func TestUnreadableRegistryIsAnError(t *testing.T) {
	_, err := Lookup(t.TempDir(), w1) // no sessions dir
	if err == nil || !IsMissing(err) {
		t.Fatal(err)
	}
}

func TestOversizedFileIsSkipped(t *testing.T) {
	dir := fixture(t, map[string]string{"big.json": entry("1", w1, strings.Repeat("a", maxFile), "/s/1.sock")})
	_, skipped, err := ReadPeers(dir)
	if err != nil || skipped != 1 {
		t.Fatal(err, skipped)
	}
}

func TestStatSocketOnRealFiles(t *testing.T) {
	if SocketLive(filepath.Join(t.TempDir(), "absent")) {
		t.Fatal("absent file is not a socket")
	}
	f := filepath.Join(t.TempDir(), "plain")
	os.WriteFile(f, nil, 0o644)
	if SocketLive(f) {
		t.Fatal("a regular file is not a socket")
	}
}

func FuzzParsePeer(f *testing.F) {
	f.Add([]byte(entry("1", w1, "n", "/s")))
	f.Add([]byte(`{"sessionId":5}`))
	f.Fuzz(func(t *testing.T, b []byte) { ParsePeer(b) })
}
