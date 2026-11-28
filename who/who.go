// Package who answers "who holds this, and who is waiting for it?" from the
// agentsync lease store and the agentscope snapshot, with each session's
// reachable SendMessage name. It is the ONE implementation: the CLI
// (`agentscope who`) and the gRPC method both call Ask.
//
// It never says "nobody" for something it could not read: an unreadable lease
// store is ErrUnreadable, and only a clean read that finds nothing is
// ErrNotFound.
package who

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-agentsync/agentscope/names"
	"github.com/go-agentsync/agentsync/lease"
)

var (
	// ErrNotFound: the stores were read cleanly and hold nothing for the query.
	ErrNotFound = errors.New("who: nothing found")
	// ErrUnreadable: a store could not be read, so no answer, not "nobody".
	ErrUnreadable = errors.New("who: unreadable")
	// ErrBadQuery: the query is neither an owner/repo nor a session id prefix.
	ErrBadQuery = errors.New("who: the query is neither owner/repo nor a session id prefix (4+ hex characters)")
)

// DefaultIdle is agentsync's default idle limit, used only to say whether a
// lease is takeable.
const DefaultIdle = 15 * time.Minute

// Roles of a Party.
const (
	RoleHolder  = "holder"
	RoleQueued  = "queued"
	RoleSession = "session" // a session matched by id that holds and awaits nothing
)

// Party is one session in the answer.
type Party struct {
	Role     string `json:"role"`
	Position int    `json:"position,omitempty"` // 1-based place in the line, queued only
	Resource string `json:"resource,omitempty"`
	Session  string `json:"session"`
	Short    string `json:"short"`
	Note     string `json:"note,omitempty"`
	// State is active, idle, no-transcript, or unknown (not in the snapshot).
	State     string      `json:"state"`
	SubAgents int         `json:"subAgents"`
	Reach     names.Reach `json:"reach"`
	// Since is when the lease was acquired, or the place in line was taken.
	Since    time.Time `json:"since,omitempty"`
	Expires  time.Time `json:"expires,omitempty"`
	Takeable bool      `json:"takeable,omitempty"`
}

// Result is the answer. Parties are the holder(s) first, then the line in
// first-come order.
type Result struct {
	Query   string  `json:"query"`
	Kind    string  `json:"kind"` // resource or session
	Parties []Party `json:"parties"`
}

// maxQuery bounds a query: no repository or session id is longer.
const maxQuery = 200

var prefixRE = regexp.MustCompile(`^[0-9a-f-]{4,36}$`)

// Ask answers q: an owner/repo, or the start of a session id.
func Ask(snap model.Snapshot, claudeDir, q string, now time.Time) (Result, error) {
	q = strings.TrimSpace(q)
	if len(q) > maxQuery {
		return Result{}, ErrBadQuery
	}
	store := lease.Store{Dir: filepath.Join(claudeDir, "agentsync", "locks"), Now: func() time.Time { return now }, Idle: DefaultIdle}
	switch {
	case strings.Contains(q, "/"):
		return askResource(snap, store, q, now)
	case prefixRE.MatchString(strings.ToLower(q)):
		return askSession(snap, store, strings.ToLower(q), now)
	}
	return Result{}, ErrBadQuery
}

func party(snap model.Snapshot, id string) Party {
	p := Party{Session: id, Short: model.ShortID(id), State: "unknown"}
	for _, se := range snap.Sessions {
		if se.ID != id {
			continue
		}
		p.Reach, p.SubAgents = se.Reach, len(se.Agents)
		switch {
		case !se.HasTranscript:
			p.State = "no-transcript"
		case se.Active:
			p.State = "active"
		default:
			p.State = "idle"
		}
		if p.Note == "" {
			p.Note = snap.Task(se)
		}
	}
	return p
}

func holder(snap model.Snapshot, l lease.Lease, now time.Time, idle time.Duration) Party {
	p := party(snap, l.Owner)
	p.Role, p.Resource, p.Since, p.Expires = RoleHolder, l.Resource, l.Acquired, l.Expires
	p.Takeable = l.Takeable(now, idle)
	if l.Note != "" {
		p.Note = l.Note
	}
	return p
}

func queued(snap model.Snapshot, w lease.Waiter, pos int) Party {
	p := party(snap, w.Owner)
	p.Role, p.Position, p.Resource, p.Since = RoleQueued, pos, w.Resource, w.Since
	return p
}

func unreadable(what string, err error) error {
	return fmt.Errorf("%w: %s: %v", ErrUnreadable, what, err)
}

func askResource(snap model.Snapshot, st lease.Store, q string, now time.Time) (Result, error) {
	res := Result{Query: q, Kind: "resource"}
	cover, err := st.Covering(q)
	if err != nil {
		return Result{}, unreadable("leases", err)
	}
	for _, l := range cover {
		if !l.Expired(now) {
			res.Parties = append(res.Parties, holder(snap, l, now, st.Idle))
		}
	}
	line, err := st.Line(q)
	if err != nil {
		return Result{}, unreadable("queue", err)
	}
	for i, w := range line {
		res.Parties = append(res.Parties, queued(snap, w, i+1))
	}
	if len(res.Parties) == 0 {
		return Result{}, ErrNotFound
	}
	return res, nil
}

func askSession(snap model.Snapshot, st lease.Store, prefix string, now time.Time) (Result, error) {
	res := Result{Query: prefix, Kind: "session"}
	all, err := st.List()
	if err != nil {
		return Result{}, unreadable("leases", err)
	}
	lines := st.Lines()
	for _, se := range snap.Sessions {
		if !strings.HasPrefix(se.ID, prefix) {
			continue
		}
		n := len(res.Parties)
		for _, l := range all {
			if l.Owner == se.ID && !l.Expired(now) {
				res.Parties = append(res.Parties, holder(snap, l, now, st.Idle))
			}
		}
		for _, ws := range lines {
			for i, w := range ws {
				if w.Owner == se.ID {
					res.Parties = append(res.Parties, queued(snap, w, i+1))
				}
			}
		}
		if len(res.Parties) == n {
			p := party(snap, se.ID)
			p.Role = RoleSession
			res.Parties = append(res.Parties, p)
		}
	}
	if len(res.Parties) == 0 {
		return Result{}, ErrNotFound
	}
	return res, nil
}

// Render prints a Result for a terminal.
func Render(w io.Writer, r Result) {
	for _, p := range r.Parties {
		switch p.Role {
		case RoleHolder:
			fmt.Fprintf(w, "holds   %-34s %s", p.Resource, p.Short)
		case RoleQueued:
			fmt.Fprintf(w, "queued  %-34s %s  #%d since %s", p.Resource, p.Short, p.Position, p.Since.Format("15:04:05"))
		default:
			fmt.Fprintf(w, "session %-34s %s", "", p.Short)
		}
		fmt.Fprintf(w, "  %s  sub-agents=%d  to=%s", p.State, p.SubAgents, p.Reach)
		if p.Takeable {
			fmt.Fprint(w, "  TAKEABLE")
		}
		if p.Role == RoleHolder && !p.Expires.IsZero() {
			fmt.Fprintf(w, "  until %s", p.Expires.Format("15:04:05"))
		}
		if p.Note != "" {
			fmt.Fprintf(w, "  %q", model.Truncate(p.Note, 60))
		}
		fmt.Fprintln(w)
	}
}
