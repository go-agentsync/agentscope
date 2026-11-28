// Package names answers one question: under what name can another session
// reach this session with SendMessage?
//
// Claude Code keeps a registry of its live sessions in ~/.claude/sessions,
// one <pid>.json per process. Each file carries the sessionId, the display
// name the peer protocol uses ("name") with where it came from ("nameSource":
// auto, derived, ...), the unix socket other sessions write to
// ("messagingSocketPath") and busy/idle. Verified on this machine: the file
// 44569.json holds sessionId d7c789b4..., name "claimward", while the
// transcript's own title says "renew" -- the title is not the address.
//
// A session with no registry file, or whose socket no longer exists, is
// UNRESOLVED. The package never invents a name from a title, a slug or a
// working directory.
package names

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// maxFile bounds one registry file.
const maxFile = 1 << 20

// RefLen is how many leading characters of the session id form a [ref].
const RefLen = 6

// Peer is one registry entry.
type Peer struct {
	PID        int    `json:"pid"`
	SessionID  string `json:"sessionId"`
	Name       string `json:"name"`
	NameSource string `json:"nameSource"`
	Socket     string `json:"messagingSocketPath"`
	Status     string `json:"status"` // busy, idle, ...
	UpdatedAt  int64  `json:"updatedAt"`
}

// Reach is how to address one session.
type Reach struct {
	// Resolved is false when no live registry entry names the session.
	Resolved bool `json:"resolved"`
	// Name is the registry name, "" when unresolved.
	Name string `json:"name,omitempty"`
	// Ref disambiguates the name when two live sessions share it.
	Ref string `json:"ref,omitempty"`
	// Reachable is the exact string to put in SendMessage's `to`: Name, or
	// "Name [Ref]" when the name is shared; "" when unresolved.
	Reachable string `json:"reachable,omitempty"`
	// Status is the peer's own busy/idle report.
	Status string `json:"status,omitempty"`
}

// String is Reachable, or "(unresolved)".
func (r Reach) String() string {
	if !r.Resolved {
		return "(unresolved)"
	}
	return r.Reachable
}

// SocketLive reports whether a registry socket still exists; tests replace it.
var SocketLive = func(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode()&fs.ModeSocket != 0
}

// ParsePeer decodes one registry file.
func ParsePeer(b []byte) (Peer, bool) {
	var p Peer
	if json.Unmarshal(b, &p) != nil || p.SessionID == "" {
		return Peer{}, false
	}
	return p, true
}

// ReadPeers reads every registry entry under claudeDir. skipped counts files
// that could not be read or understood; err is set when the directory itself
// cannot be listed, which is NOT the same as "no sessions": the caller must
// report it. A missing directory is an error too.
func ReadPeers(claudeDir string) (peers []Peer, skipped int, err error) {
	dir := filepath.Join(claudeDir, "sessions")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, err
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		f, err := os.Open(filepath.Join(dir, e.Name()))
		if err != nil {
			skipped++
			continue
		}
		b, err := io.ReadAll(io.LimitReader(f, maxFile+1))
		f.Close()
		if err != nil || len(b) > maxFile {
			skipped++
			continue
		}
		p, ok := ParsePeer(b)
		if !ok {
			skipped++
			continue
		}
		peers = append(peers, p)
	}
	return peers, skipped, nil
}

// Index resolves session ids against one reading of the registry.
type Index struct {
	bySession map[string]Peer
	count     map[string]int // live peers per name
}

// NewIndex keeps the live peers: a name, and a socket that still exists. When
// a session has several entries the most recently updated wins.
func NewIndex(peers []Peer) *Index {
	ix := &Index{bySession: map[string]Peer{}, count: map[string]int{}}
	for _, p := range peers {
		if p.Name == "" || p.Socket == "" || !SocketLive(p.Socket) {
			continue
		}
		if old, ok := ix.bySession[p.SessionID]; ok && old.UpdatedAt >= p.UpdatedAt {
			continue
		}
		ix.bySession[p.SessionID] = p
	}
	for _, p := range ix.bySession {
		ix.count[p.Name]++
	}
	return ix
}

// Reach is how to address the session with this full id.
func (ix *Index) Reach(sessionID string) Reach {
	p, ok := ix.bySession[sessionID]
	if !ok {
		return Reach{}
	}
	r := Reach{Resolved: true, Name: p.Name, Reachable: p.Name, Status: p.Status}
	if ix.count[p.Name] > 1 {
		r.Ref = p.SessionID
		if len(r.Ref) > RefLen {
			r.Ref = r.Ref[:RefLen]
		}
		r.Reachable = p.Name + " [" + r.Ref + "]"
	}
	return r
}

// Sessions lists the live session ids, sorted.
func (ix *Index) Sessions() []string {
	out := make([]string, 0, len(ix.bySession))
	for id := range ix.bySession {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// Lookup reads the registry under claudeDir and resolves one session id. It
// is the library entry point for other tools (agentsync).
func Lookup(claudeDir, sessionID string) (Reach, error) {
	peers, _, err := ReadPeers(claudeDir)
	if err != nil {
		return Reach{}, err
	}
	return NewIndex(peers).Reach(sessionID), nil
}

// IsMissing reports whether err means the registry directory is absent.
func IsMissing(err error) bool { return errors.Is(err, fs.ErrNotExist) }
