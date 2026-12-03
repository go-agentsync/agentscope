package usage

import (
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/go-agentsync/agentscope/bgtask"
	"github.com/go-agentsync/agentscope/names"
)

// maxBgEvents bounds the background events kept: a parked agent is notified every
// few minutes, so the bound is generous.
const maxBgEvents = 20000

// foldBg keeps the background launches and notifications of one transcript line.
func (s *Scanner) foldBg(line []byte, fs *fileState) {
	for _, e := range bgtask.Parse(line, fs.ses, fs.proj, s.home, &fs.Pend) {
		if e.T < s.bgCut.Unix() {
			continue
		}
		s.bgs = append(s.bgs, e)
		if len(s.bgs) > maxBgEvents {
			s.bgs = s.bgs[len(s.bgs)-maxBgEvents:]
		}
		s.dirty = true
	}
}

// pruneBg drops the background events older than the window.
func (s *Scanner) pruneBg() {
	kept := s.bgs[:0]
	for _, e := range s.bgs {
		if e.T >= s.bgCut.Unix() {
			kept = append(kept, e)
		}
	}
	if len(kept) != len(s.bgs) {
		s.dirty = true
	}
	s.bgs = kept
}

// projectOf is the project directory (under the transcript root) a transcript
// belongs to: the first element of its path below the root, "" outside it.
func (s *Scanner) projectOf(p string) string {
	rel, err := filepath.Rel(s.root, p)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return ""
	}
	first, _, below := strings.Cut(rel, string(filepath.Separator))
	if !below { // a file directly under the root belongs to no project
		return ""
	}
	return first
}

// BgEvents is the background launches and notifications of the last
// model.BgWindowSec, oldest first.
func (s *Scanner) BgEvents() []bgtask.Event {
	out := append([]bgtask.Event(nil), s.bgs...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].T < out[j].T })
	return out
}

// liveSessions is the sessions of the registry (claudeDir/sessions) whose
// messaging socket still exists: a session with no live process has no entry
// there that counts. nil when the registry cannot be read, which is not "no
// session is live".
func liveSessions(claudeDir string) map[string]bgtask.Session {
	peers, _, err := names.ReadPeers(claudeDir)
	if err != nil {
		return nil
	}
	out := map[string]bgtask.Session{}
	at := map[string]int64{}
	for _, p := range peers {
		if p.Socket == "" || !names.SocketLive(p.Socket) {
			continue
		}
		if old, ok := at[p.SessionID]; ok && old >= p.UpdatedAt {
			continue
		}
		at[p.SessionID] = p.UpdatedAt
		out[p.SessionID] = bgtask.Session{Idle: p.Status == "idle"}
	}
	return out
}

// backgroundInput is what the background-tasks view is built from at now.
func (e *Engine) backgroundInput(now time.Time) bgtask.Input {
	in := bgtask.Input{Now: now, Events: e.scan.BgEvents(), Scanned: e.scan.Scanned(), Unreadable: e.scan.Unreadable()}
	if e.tasks != nil {
		in.Stat = e.tasks.Stat
	}
	if e.claudeDir != "" {
		in.Sessions = liveSessions(e.claudeDir)
	}
	return in
}
