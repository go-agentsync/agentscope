package guard

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/go-gitsafe/gitsafe/redact"
)

// MaxExcerpt bounds an excerpt, in runes.
const MaxExcerpt = 200

// Excerpt is what is kept of a refusal to show beside its count: the gate's own
// words only. It is cut before the command the gate quotes ("it matched ..."),
// which is the tool input and never kept, passed through gitsafe's redaction so a
// token-shaped string does not reach the screen, has its home directory written
// "~", has its white space collapsed and is capped at MaxExcerpt runes.
func Excerpt(body, home string) string {
	if strings.HasPrefix(body, "{") { // a PreToolUse deny: the reason is its words
		var d struct {
			Out struct {
				Reason string `json:"permissionDecisionReason"`
			} `json:"hookSpecificOutput"`
		}
		if json.Unmarshal([]byte(body), &d) == nil && d.Out.Reason != "" {
			body = d.Out.Reason
		}
	}
	for _, m := range []string{"it matched", "It matched"} {
		if i := strings.Index(body, m); i >= 0 {
			body = body[:i]
		}
	}
	body = redact.New().String(body)
	if home != "" && home != "/" {
		body = strings.ReplaceAll(body, home, "~")
	}
	body = strings.Join(strings.Fields(body), " ")
	if r := []rune(body); len(r) > MaxExcerpt {
		body = string(r[:MaxExcerpt-1]) + "…"
	}
	return body
}

// StopGate names the gate behind a Stop hook's blocking error from the hook's
// command line: the base name of its program ("~/.local/bin/quotaclaim --x" is
// quotaclaim). A program that is no known gate is Other.
func StopGate(command string) string {
	f := strings.Fields(command)
	if len(f) == 0 {
		return Other
	}
	base := filepath.Base(f[0])
	if base == "agentsync" {
		return Agentsync
	}
	for _, g := range Gates {
		if g == base {
			return g
		}
	}
	return Other
}
