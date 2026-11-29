package budget

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-gitsafe/gitsafe/ghbudget"
)

const secret = "ghp_THISISASECRETTOKENVALUE0123456789"

var t0 = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

// rateServer answers GET /rate_limit and records every request it gets.
type rateServer struct {
	mu   sync.Mutex
	reqs []string
	auth []string
	code int
	body string
}

func (s *rateServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.reqs = append(s.reqs, r.Method+" "+r.URL.RequestURI())
	s.auth = append(s.auth, r.Header.Get("Authorization"))
	s.mu.Unlock()
	if s.code != 0 {
		w.WriteHeader(s.code)
		return
	}
	fmt.Fprint(w, s.body)
}

func (s *rateServer) requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.reqs...)
}

func body(remaining int, reset time.Time) string {
	return fmt.Sprintf(`{"resources":{"core":{"limit":5000,"used":%d,"remaining":%d,"reset":%d}}}`,
		5000-remaining, remaining, reset.Unix())
}

// fixture makes a token file, a ledger path and an engine over a rate server.
func fixture(t *testing.T, srv *rateServer, withToken bool) (*Engine, *clock, string) {
	t.Helper()
	dir := t.TempDir()
	tok := filepath.Join(dir, ".github-token")
	if withToken {
		if err := os.WriteFile(tok, []byte(secret+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	c := &clock{t: t0}
	led := filepath.Join(dir, "calls.jsonl")
	return New(Config{LedgerPath: led, TokenFile: tok, Base: ts.URL, Client: ts.Client(), Now: c.now}), c, led
}

func writeLedger(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func call(at time.Time, session, program, token string, used, remaining int, reset time.Time, extra string) string {
	return fmt.Sprintf(`{"at":%q,"session":%q,"program":%q,"method":"GET","route":"/x","status":200,"resource":"core","limit":5000,"used":%d,"remaining":%d,"reset":%q,"observed_at":%q,"source":"headers","token":%q%s}`,
		at.Format(time.RFC3339), session, program, used, remaining, reset.Format(time.RFC3339), at.Format(time.RFC3339), token, extra)
}

func TestNoTokenNoLedgerIsNotMeasuredNeverZero(t *testing.T) {
	srv := &rateServer{}
	e, _, _ := fixture(t, srv, false)
	v := e.View(context.Background())
	if v.Cell.State != model.NotMeasured || v.Cell.Level() != model.LevelGrey {
		t.Fatalf("cell = %+v", v.Cell)
	}
	if !strings.Contains(v.Cell.Reason, "token") || !strings.Contains(v.Cell.Reason, "ledger empty") {
		t.Fatalf("reason = %q", v.Cell.Reason)
	}
	if len(v.Rows) != 0 || v.UnattributedKnown {
		t.Fatalf("a view that measured nothing shows %d rows, unattributed known %v", len(v.Rows), v.UnattributedKnown)
	}
	if got := srv.requests(); len(got) != 0 {
		t.Fatalf("no token, yet requests %v", got)
	}
}

func TestRateLimitOnlyRequestAndNoTokenInView(t *testing.T) {
	srv := &rateServer{body: body(4200, t0.Add(30*time.Minute))}
	e, _, _ := fixture(t, srv, true)
	v := e.View(context.Background())
	if got := srv.requests(); len(got) != 1 || got[0] != "GET /rate_limit" {
		t.Fatalf("requests = %v, want exactly GET /rate_limit", got)
	}
	if len(v.Rows) != 1 || v.Rows[0].Remaining != 4200 || v.Rows[0].Source != "rate_limit" {
		t.Fatalf("rows = %+v", v.Rows)
	}
	if v.Rows[0].File != ".github-token" || v.Rows[0].Token != ghbudget.Fingerprint(secret) {
		t.Fatalf("row = %+v", v.Rows[0])
	}
	// The ledger is empty: who spent it is not measured, and it says so.
	if v.Cell.State != model.Partial || !strings.Contains(v.Cell.Reason, "ledger empty") || v.UnattributedKnown {
		t.Fatalf("cell = %+v unattributedKnown=%v", v.Cell, v.UnattributedKnown)
	}
	if v.Cell.Level() != model.LevelAmber {
		t.Fatalf("a partial view must not be green: %v", v.Cell.Level())
	}
	// Nothing the view says contains the token.
	if s := fmt.Sprintf("%+v", *v); strings.Contains(s, secret) || strings.Contains(s, secret[:10]) {
		t.Fatalf("the view leaks the token: %s", s)
	}
}

func TestRateLimitAtMostOncePerMinute(t *testing.T) {
	srv := &rateServer{body: body(4000, t0.Add(30*time.Minute))}
	e, c, _ := fixture(t, srv, true)
	ctx := context.Background()
	e.View(ctx)
	c.t = t0.Add(59 * time.Second)
	e.View(ctx)
	if n := len(srv.requests()); n != 1 {
		t.Fatalf("requests after 59 s = %d, want 1", n)
	}
	c.t = t0.Add(60 * time.Second)
	e.View(ctx)
	if n := len(srv.requests()); n != 2 {
		t.Fatalf("requests after 60 s = %d, want 2", n)
	}
}

func TestFreshLedgerReadingSpendsNothing(t *testing.T) {
	srv := &rateServer{body: body(1, t0)}
	e, _, led := fixture(t, srv, true)
	fp := ghbudget.Fingerprint(secret)
	writeLedger(t, led, call(t0.Add(-10*time.Second), "sess-1234567890", "ratewait", fp, 100, 4900, t0.Add(40*time.Minute), ""))
	v := e.View(context.Background())
	if n := len(srv.requests()); n != 0 {
		t.Fatalf("a ledger reading 10 s old, yet requests %v", srv.requests())
	}
	if len(v.Rows) != 1 || v.Rows[0].Remaining != 4900 || v.Rows[0].Source != "headers" {
		t.Fatalf("rows = %+v", v.Rows)
	}
}

func TestRateLimitFailureIsPartialNotZero(t *testing.T) {
	srv := &rateServer{code: http.StatusInternalServerError}
	e, _, led := fixture(t, srv, true)
	// Another token's headers are in the ledger; ours cannot be read.
	writeLedger(t, led, call(t0.Add(-time.Second), "s", "prwait", "deadbeef", 10, 4990, t0.Add(time.Hour), ""))
	v := e.View(context.Background())
	if len(v.Rows) != 1 || v.Rows[0].Token != "deadbeef" || v.Rows[0].File != "" {
		t.Fatalf("rows = %+v", v.Rows)
	}
	if v.Cell.State != model.Partial || !strings.Contains(v.Cell.Reason, "/rate_limit unreadable") {
		t.Fatalf("cell = %+v", v.Cell)
	}
}

func TestLedgerMissingVersusUnreadable(t *testing.T) {
	srv := &rateServer{body: body(3000, t0.Add(time.Hour))}
	e, _, led := fixture(t, srv, true)
	// A directory where the ledger should be: unreadable, not "empty".
	if err := os.Mkdir(led, 0o700); err != nil {
		t.Fatal(err)
	}
	v := e.View(context.Background())
	if v.Cell.State != model.Partial || !strings.Contains(v.Cell.Reason, "ledger unreadable") {
		t.Fatalf("cell = %+v", v.Cell)
	}
	if v.UnattributedKnown || len(v.Spenders) != 0 {
		t.Fatalf("an unreadable ledger attributed spend: %+v", v)
	}
}

func TestTornLinesAreShown(t *testing.T) {
	srv := &rateServer{body: body(3000, t0.Add(time.Hour))}
	e, _, led := fixture(t, srv, true)
	fp := ghbudget.Fingerprint(secret)
	writeLedger(t, led, `{"at":"torn`, call(t0.Add(-time.Second), "s", "p", fp, 1, 4999, t0.Add(time.Hour), ""))
	v := e.View(context.Background())
	if v.Torn != 1 || !strings.Contains(v.Cell.Reason, "unreadable lines") {
		t.Fatalf("torn=%d cell=%+v", v.Torn, v.Cell)
	}
}

func TestSpendersAndUnattributed(t *testing.T) {
	srv := &rateServer{body: body(4500, t0.Add(time.Hour))}
	e, _, led := fixture(t, srv, true)
	fp := ghbudget.Fingerprint(secret)
	reset := t0.Add(50 * time.Minute)
	writeLedger(t, led,
		call(t0.Add(-50*time.Second), "aaaaaaaa-1111", "ratewait", fp, 10, 4990, reset, ""),
		call(t0.Add(-40*time.Second), "aaaaaaaa-1111", "ratewait", fp, 11, 4989, reset, ""),
		call(t0.Add(-30*time.Second), "bbbbbbbb-2222", "prwait", fp, 12, 4988, reset, ""),
		// a gap of 20 units nobody recorded
		call(t0.Add(-20*time.Second), "bbbbbbbb-2222", "prwait", fp, 33, 4967, reset, ""),
	)
	v := e.View(context.Background())
	if !v.UnattributedKnown || v.Unattributed == 0 {
		t.Fatalf("unattributed = %d known=%v; the gap must show, not fold into zero", v.Unattributed, v.UnattributedKnown)
	}
	if len(v.Spenders) != 2 || v.Spenders[0].Session != "aaaaaaaa" && v.Spenders[0].Session != "bbbbbbbb" {
		t.Fatalf("spenders = %+v", v.Spenders)
	}
	got := []string{}
	for _, s := range v.Spenders {
		got = append(got, fmt.Sprintf("%s/%s=%d/%d", s.Session, s.Program, s.Calls, s.Units))
	}
	sort.Strings(got)
	if strings.Join(got, ",") != "aaaaaaaa/ratewait=2/2,bbbbbbbb/prwait=2/2" {
		t.Fatalf("spenders = %v", got)
	}
}

func TestSecondaryLimitTurnsRowRed(t *testing.T) {
	srv := &rateServer{body: body(4900, t0.Add(time.Hour))}
	e, c, led := fixture(t, srv, true)
	fp := ghbudget.Fingerprint(secret)
	writeLedger(t, led,
		call(t0.Add(-5*time.Minute), "s", "ghmerge", fp, 100, 4900, t0.Add(time.Hour), `,"secondary":true`))
	v := e.View(context.Background())
	if len(v.Rows) != 1 || v.Rows[0].Secondary == 0 {
		t.Fatalf("rows = %+v", v.Rows)
	}
	if got := v.Rows[0].Level(c.t); got != model.LevelRed {
		t.Fatalf("level = %v, want red: remaining is high, the secondary limit answered 5 min ago", got)
	}
	if got := v.Rows[0].Level(c.t.Add(11 * time.Minute)); got != model.LevelGreen {
		t.Fatalf("level 16 min after = %v, want green", got)
	}
}

func TestFilesAreNotLeakedIntoLedgerRead(t *testing.T) {
	// A ledger line whose token field is not a fingerprint is refused by the
	// library, so a hand-written line cannot carry a token onto the screen.
	srv := &rateServer{body: body(4000, t0.Add(time.Hour))}
	e, _, led := fixture(t, srv, true)
	writeLedger(t, led, call(t0.Add(-time.Second), "s", "p", secret, 1, 4999, t0.Add(time.Hour), ""))
	v := e.View(context.Background())
	if v.Torn != 1 {
		t.Fatalf("torn = %d, want 1", v.Torn)
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "%+v", *v)
	if strings.Contains(b.String(), secret) {
		t.Fatal("token on screen")
	}
}

func TestRowLevel(t *testing.T) {
	now := time.Unix(1000, 0)
	cases := []struct {
		name string
		r    model.BudgetRow
		want model.Level
	}{
		{"healthy", model.BudgetRow{Limit: 5000, Remaining: 2500, Observed: 1}, model.LevelGreen},
		{"at ten percent", model.BudgetRow{Limit: 5000, Remaining: 500, Observed: 1}, model.LevelGreen},
		{"below ten percent", model.BudgetRow{Limit: 5000, Remaining: 499, Observed: 1}, model.LevelRed},
		{"no limit is not green", model.BudgetRow{Remaining: 0}, model.LevelGrey},
		{"secondary at the edge", model.BudgetRow{Limit: 5000, Remaining: 4000, Observed: 1, Secondary: now.Add(-15 * time.Minute).Unix()}, model.LevelRed},
		{"secondary just past", model.BudgetRow{Limit: 5000, Remaining: 4000, Observed: 1, Secondary: now.Add(-15*time.Minute - time.Second).Unix()}, model.LevelGreen},
	}
	for _, c := range cases {
		if got := c.r.Level(now); got != c.want {
			t.Errorf("%s: level %v, want %v", c.name, got, c.want)
		}
	}
}
