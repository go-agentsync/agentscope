package demo

import (
	"time"

	"github.com/go-agentsync/agentscope/model"
)

// GuardMode says what the Guardrails tab has to show.
type GuardMode int

const (
	// GuardNone: the first pass has not ended (nil data).
	GuardNone GuardMode = iota
	// GuardMeasured: the ledger was read and gates refuse.
	GuardMeasured
	// GuardUnread: `recur` could not be read, so nothing is claimed about it.
	GuardUnread
)

// BudgetMode says what the REST budget pane has to show.
type BudgetMode int

const (
	// BudgetNone: the view has not been built yet (nil data).
	BudgetNone BudgetMode = iota
	// BudgetRunning: the budget is low and someone is spending it.
	BudgetRunning
	// BudgetUnread: no token file and an empty ledger: nothing is claimed.
	BudgetUnread
)

// diagBudget is the REST budget pane's data: a core budget under a tenth of its
// limit with a secondary limit in the last minutes, three spenders and the spend
// the ledger could not name; or a view that measured nothing.
func diagBudget(m BudgetMode) *model.Budget {
	switch m {
	case BudgetRunning:
		return &model.Budget{
			At:   Epoch.Unix(),
			Cell: model.Cell{State: model.Partial, Reason: "ledger has unreadable lines"},
			Rows: []model.BudgetRow{
				{Token: "5f3a91c2", File: ".github-token", Resource: "core", Limit: 5000, Remaining: 380, Reset: Epoch.Add(21 * time.Minute).Unix(),
					Observed: Epoch.Add(-20 * time.Second).Unix(), Source: "rate_limit", Secondary: Epoch.Add(-3 * time.Minute).Unix()},
				{Token: "5f3a91c2", File: ".github-token", Resource: "graphql", Limit: 5000, Remaining: 4890, Reset: Epoch.Add(33 * time.Minute).Unix(),
					Observed: Epoch.Add(-95 * time.Second).Unix(), Source: "headers"},
			},
			Spenders: []model.BudgetSpender{
				{Session: model.ShortID(sessionID(1)), Program: "prwait", Calls: 1240, Units: 1240},
				{Session: model.ShortID(sessionID(0)), Program: "ghget", Calls: 610, Units: 610},
				{Program: "ratewait", Calls: 40, Units: 40},
			},
			Unattributed: 2100, UnattributedKnown: true, Torn: 2,
		}
	case BudgetUnread:
		return &model.Budget{At: Epoch.Unix(), Cell: model.Cell{State: model.NotMeasured, Reason: "no readable token file; ledger empty"}}
	}
	return nil
}

// QueueMode says what the lease queue pane has to show.
type QueueMode int

const (
	// QueueNone: the view has not been built yet (nil data).
	QueueNone QueueMode = iota
	// QueueWaiting: sessions wait behind an idle holder and a queue file is torn.
	QueueWaiting
)

// diagQueues is the lease queue pane's data: two sessions wait for the
// repository session 3 still holds while idle, one waits behind a busy holder,
// and one queue file could not be read.
func diagQueues(m QueueMode) *model.Queues {
	if m != QueueWaiting {
		return nil
	}
	return &model.Queues{
		At:     Epoch.Unix(),
		Cell:   model.Cell{State: model.Partial, Reason: "1 queue file(s) unreadable"},
		Unread: 1,
		Rows: []model.QueueRow{
			{Resource: "acme-demo/billing", Holder: sessionID(5), HolderKnown: true, Expires: Epoch.Add(10 * time.Minute).Unix(),
				Waiters: []model.QueueWaiter{{Session: sessionID(4), Since: Epoch.Add(-4 * time.Minute).Unix(), Position: 1}}},
			{Resource: "example-labs/docs-site", Holder: sessionID(3), HolderKnown: true, Expires: Epoch.Add(25 * time.Minute).Unix(), Idle: true,
				Waiters: []model.QueueWaiter{
					{Session: sessionID(1), Since: Epoch.Add(-12 * time.Minute).Unix(), Position: 1},
					{Session: sessionID(2), Since: Epoch.Add(-7 * time.Minute).Unix(), Position: 2},
				}},
		},
	}
}

// RefusalMode says what the refusals pane has to show.
type RefusalMode int

const (
	// RefusalNone: the view has not been built yet (nil data).
	RefusalNone RefusalMode = iota
	// RefusalBurst: a session was refused three times by one gate, another once.
	RefusalBurst
)

// diagRefusals is the refusals pane's data: session 2 was refused three times
// within fifteen minutes by the replystamp gate (red), session 4 once by another.
func diagRefusals(m RefusalMode) *model.Refusals {
	if m != RefusalBurst {
		return nil
	}
	return &model.Refusals{
		At:    Epoch.Unix(),
		Cell:  model.Cell{State: model.Measured},
		Check: model.RefusalCheck{Transcript: 3, Log: 3, State: model.LogOK},
		Rows: []model.RefusalRow{
			{Session: sessionID(2), Gate: "replystamp", Count: 3, Last: Epoch.Add(-2 * time.Minute).Unix(), Why: model.RefusalBurst,
				Excerpts: []model.RefusalExcerpt{
					{At: Epoch.Add(-2 * time.Minute).Unix(), Gate: "replystamp", Text: "the reply does not start with the local date and time"},
					{At: Epoch.Add(-6 * time.Minute).Unix(), Gate: "replystamp", Text: "the reply does not start with the local date and time"},
					{At: Epoch.Add(-11 * time.Minute).Unix(), Gate: "guard-bash", Text: "a pipeline: write a Go program instead"},
				}},
			{Session: sessionID(4), Gate: "guard-bash", Count: 1, Last: Epoch.Add(-40 * time.Minute).Unix(),
				Excerpts: []model.RefusalExcerpt{
					{At: Epoch.Add(-40 * time.Minute).Unix(), Gate: "guard-bash", Text: "gh is retired: use ghget"},
				}},
		},
	}
}

// ToolMode says what the tools pane has to show.
type ToolMode int

const (
	// ToolNone: the view has not been built yet (nil data).
	ToolNone ToolMode = iota
	// ToolTrouble: one tool unverified, one built from a working tree, one behind.
	ToolTrouble
)

// diagTools is the tools pane's data: 61 tools, one the checksum database could not
// confirm (red), two built from a working tree (amber), one source reader built by
// an older toolchain and one behind its release (amber).
func diagTools(m ToolMode) *model.Tools {
	if m != ToolTrouble {
		return nil
	}
	return &model.Tools{
		At: Epoch.Unix(), Cell: model.Cell{State: model.Measured}, Dir: "~/.local/bin", Want: "go1.27.4",
		Verified: 56, Unverified: 1, NoSum: 2, ToolchainBehind: 1, ReleaseBehind: 1,
		Rows: []model.ToolRow{
			{Name: "demo-measure", Sum: model.SumUnverified, Why: "1 module(s) not confirmed by sum.golang.org: acme-demo/measure@v0.9.0 (404)",
				GoVersion: "go1.27.4", Release: model.RelCurrent},
			{Name: "demo-deadcode", Sum: model.SumVerified, GoVersion: "go1.26.2", ReadsSource: true, ToolchainBehind: true, Release: model.RelCurrent},
			{Name: "demo-ghnew", Sum: model.SumVerified, GoVersion: "go1.27.4", Release: model.RelBehind, Installed: "v0.11.0", Latest: "v0.13.2", Behind: 3},
			{Name: "demo-fontcmp", Sum: model.SumNoSum, Why: "main module (devel) has no recorded h1: built from a working tree, nothing published to compare",
				GoVersion: "go1.27.4", Release: model.RelBuiltLocally},
			{Name: "demo-texmfwrap", Sum: model.SumNoSum, Why: "main module (devel) has no recorded h1: built from a working tree, nothing published to compare",
				GoVersion: "go1.27.4", Release: model.RelBuiltLocally},
		},
	}
}

// CloneMode says what the clones pane has to show.
type CloneMode int

const (
	// CloneNone: the view has not been built yet (nil data).
	CloneNone CloneMode = iota
	// CloneTrouble: commits only on this disk, an orphan worktree, dirty and behind clones.
	CloneTrouble
)

// diagClones is the clones pane's data: 212 clones under an invented workspace, one
// holding commits no remote has and one orphan worktree (red), a dirty one, one
// behind its last fetch and one on a branch tracking nothing (amber).
func diagClones(m CloneMode) *model.Clones {
	if m != CloneTrouble {
		return nil
	}
	return &model.Clones{
		At: Epoch.Unix(), Cell: model.Cell{State: model.Measured}, Root: "~/work",
		Total: 212, Current: 207, Dirty: 1, Behind: 1, Orphan: 1, Unknown: 2, Worktree: 9,
		Ahead: 1, NoUpstream: 2, ElapsedMs: 4200,
		Rows: []model.CloneRow{
			{Path: "acme-demo/billing-api", Kind: "clone", Branch: "fix-rounding", Verdict: model.CloneCurrent, Ahead: 3,
				Why: "level with origin/fix-rounding as of a fetch 4h0m0s ago"},
			{Path: "acme-demo/billing-api-old", Kind: "worktree", Branch: "spike", Verdict: model.CloneOrphan,
				Why: "its git dir is gone (the main clone was removed or moved)"},
			{Path: "acme-demo/web-shell", Kind: "clone", Branch: "main", Verdict: model.CloneBehind, Behind: 7,
				Why: "behind 7 of origin/main as of a fetch 26h0m0s ago"},
			{Path: "acme-demo/notes", Kind: "clone", Branch: "main", Verdict: model.CloneDirty, Dirty: 2, Untracked: 1,
				Why: "2 changed, 1 untracked"},
			{Path: "acme-demo/scratch", Kind: "clone", Branch: "idea", Verdict: model.CloneUnknown, NoUpstream: true,
				Why: "no upstream: behind not measurable"},
		},
	}
}

// BgMode says what the background-tasks pane has to show.
type BgMode int

const (
	// BgNone: the view has not been built yet (nil data).
	BgNone BgMode = iota
	// BgTrouble: a quota failure nothing resumed, a shell over four hours, a task an
	// idle session left, a notification storm, an orphan and an unknown one.
	BgTrouble
)

// diagBackground is the background pane's data: 41 tasks of the last 48 hours
// under invented sessions, four of them red, two amber (one inferred only).
func diagBackground(m BgMode) *model.Background {
	if m != BgTrouble {
		return nil
	}
	at := func(ago time.Duration) int64 { return Epoch.Add(-ago).Unix() }
	return &model.Background{
		At: Epoch.Unix(), Cell: model.Cell{State: model.Measured},
		Running: 3, Waiting: 2, Unknown: 1, Orphaned: 1, Failed: 2, Finished: 31, Stopped: 1,
		Sessions: 4, Storms: 1,
		Rows: []model.BgRow{
			{Session: sessionID(1), ID: "a4f1c9", Kind: model.BgAgent, Title: "review the billing PR", State: model.BgFailed,
				Start: at(7 * time.Hour), Last: at(6 * time.Hour), Notes: 1, Why: model.BgQuota,
				Detail: "API Error: You've hit your 5-hour limit"},
			{Session: sessionID(0), ID: "b81d20", Kind: model.BgBash, Title: "wait for CI of PR 118", State: model.BgRunning,
				Waits: "PR acme-demo/billing-api#118", Start: at(5*time.Hour + 20*time.Minute), Last: at(2 * time.Minute), Why: model.BgLong,
				Output: "pending: test (linux)"},
			{Session: sessionID(3), ID: "b02e77", Kind: model.BgBash, Title: "soak test of the importer", State: model.BgUnknown,
				Start: at(3 * time.Hour), Last: at(95 * time.Minute), Why: model.BgStuck, Output: "imported 4,120 of 9,000 rows"},
			{Session: sessionID(2), ID: "a9c3d1", Kind: model.BgAgent, Title: "watch the release pipeline", State: model.BgWaiting,
				Start: at(9 * time.Hour), Last: at(4 * time.Minute), Notes: 14, Why: model.BgStorm},
			{Session: sessionID(5), ID: "b5510c", Kind: model.BgBash, Title: "rebuild the docs index", State: model.BgOrphaned,
				Start: at(26 * time.Hour), Last: at(26 * time.Hour)},
			{Session: sessionID(0), ID: "a77e42", Kind: model.BgAgent, Title: "benchmark the parser", State: model.BgFailed,
				Start: at(3 * time.Hour), Last: at(2 * time.Hour), Notes: 1, Detail: "Agent stalled: no progress for 600s"},
		},
	}
}

// DiagOpts picks the diagnostic situation of DiagSnapshot.
type DiagOpts struct {
	LabColor, PersonalColor string
	PersonalAlias           string // "" keeps "Personal"
	QuotaErr                bool   // the quota API refused: the notes say so
	Guard                   GuardMode
	Budget                  BudgetMode
	Queues                  QueueMode
	Refusals                RefusalMode
	Tools                   ToolMode
	Clones                  CloneMode
	Background              BgMode
}

const (
	keyStale = "d3m0c003"
	// The situations below are invented; their numbers are what the captions say.
	diagLabSession = 91
	diagLabWeek    = 97
)

// DiagSnapshot is the picture a diagnosis starts from, at Epoch: Snapshot's
// five sessions, changed so that every kind of trouble the screen can show is
// in it. Session 0 is near compaction (95 % of its window) and its reviewer
// sub-agent is hot; session 1 is hot; session 3 is idle for hours yet still
// holds a repository; session 5 has no transcript and holds a lease; four
// leases have expired; three anomalies are listed; the Acme Lab account is at
// 97 % of its week; one account's reading is stale and one is not counted.
func DiagSnapshot(o DiagOpts) model.Snapshot {
	s := Snapshot(o.LabColor, o.PersonalColor)
	sp := usageSpec{labColor: o.LabColor, personalColor: o.PersonalColor, labAlias: "Acme Lab", personalAlias: "Personal", labSession: diagLabSession, labWeek: diagLabWeek}
	if o.PersonalAlias != "" {
		sp.personalAlias = o.PersonalAlias
	}
	if o.QuotaErr {
		sp.quotaErr = "quota API: HTTP 429 (too many requests)"
	}
	sp.extraCapacity = []model.CapacityItem{
		{Key: keyStale, Label: "Claude Code", Alias: "Old laptop", Plan: "pro", SessionOK: true, Session: 10, WeeklyOK: true, Weekly: 55, Stale: true},
		{Label: "Claude Code", Unknown: true},
	}
	s.Usage = usageFrom(sp)
	s.Usage.Capacity.AccountWeeks, s.Usage.Capacity.Counted = 0.79, 2
	s.Guardrails = diagGuardrails(o.Guard)
	s.Budget = diagBudget(o.Budget)
	s.Queues = diagQueues(o.Queues)
	s.Refusals = diagRefusals(o.Refusals)
	s.Tools = diagTools(o.Tools)
	s.Clones = diagClones(o.Clones)
	s.Background = diagBackground(o.Background)

	// Context pressure: calm, fair, warm, hot and critical are all on screen.
	s.Sessions[0].Context = 190_000
	s.Sessions[0].Agents[0].Context = 150_000
	s.Sessions[1].Context = 150_000
	s.Sessions[2].Context = 91_000

	// Session 3 is idle for hours and still holds its repository.
	s.Sessions[3].LastActivity = Epoch.Add(-3 * time.Hour)
	s.Sessions[3].Models[0].Last = s.Sessions[3].LastActivity
	s.Leases = append(s.Leases, model.Lease{
		Resource: "example-labs/docs-site", Repo: "example-labs/docs-site", Kind: model.KindRepo, Owner: sessionID(3), PID: 4003,
		Note: "demo: install guide, held while idle", Acquired: Epoch.Add(-3 * time.Hour), Expires: Epoch.Add(25 * time.Minute),
	})

	// Session 5 has no transcript: its lease has no owner to ask.
	orphan := sessionID(5)
	s.Sessions = append(s.Sessions, model.Session{
		ID: orphan, Short: model.ShortID(orphan), Title: "Migrate the billing schema", Cwd: "/work/acme-demo/billing", CwdRepo: "acme-demo/billing",
		Branch: "feat/schema", LastActivity: Epoch.Add(-50 * time.Minute),
	})
	s.Leases = append(s.Leases, model.Lease{
		Resource: "acme-demo/billing", Repo: "acme-demo/billing", Kind: model.KindRepo, Owner: orphan, PID: 4005,
		Note: "demo: migrate the billing schema", Acquired: Epoch.Add(-50 * time.Minute), Expires: Epoch.Add(10 * time.Minute),
	})

	// Expired leases: history, listed in the details, drawn on request. Three are
	// in one organisation, so the graph folds them into one node.
	for i, r := range []string{"example-labs/notebook-cli", "example-labs/notebook-docs", "example-labs/benchmarks", "acme-demo/old-site"} {
		s.Leases = append(s.Leases, model.Lease{
			Resource: r, Repo: r, Kind: model.KindRepo, Owner: sessionID(4), PID: 4004,
			Note: "demo: triage", Acquired: Epoch.Add(-time.Duration(6+i) * time.Hour), Expires: Epoch.Add(-time.Duration(20+10*i) * time.Minute), Expired: true,
		})
	}

	s.Anomalies = []model.Anomaly{
		{Kind: model.AnomalyOrphanLease, Subject: model.ShortID(orphan), Detail: "acme-demo/billing"},
		{Kind: model.AnomalyUnknownSender, Subject: "d3m0ffff", Detail: "tell to " + model.ShortID(sessionID(1))},
		{Kind: model.AnomalyBadLine, Subject: model.ShortID(sessionID(2)), Detail: "line 412"},
	}
	s.Stats = model.Stats{TranscriptsSeen: 6, TranscriptsRead: 5, LeasesRead: 9, LeasesTorn: 1, TellsRead: 1, SubAgentsRead: 3, SessionRecords: 5}
	return s
}

// week is the Monday 00:00 UTC of Epoch's week.
var week = time.Date(2030, 1, 14, 0, 0, 0, 0, time.UTC)

// diagGuardrails is the Guardrails tab's data: six lessons, three refusing gates
// and twelve weeks, from integer arithmetic only.
func diagGuardrails(m GuardMode) *model.Guardrails {
	switch m {
	case GuardNone:
		return nil
	case GuardUnread:
		return &model.Guardrails{At: Epoch.Unix(), RecurMeasured: false, RecurErr: "recur: command not found", RefusalsMeasured: true}
	}
	const weeks = 12
	g := &model.Guardrails{
		At: Epoch.Unix(), RecurMeasured: true, RefusalsMeasured: true,
		Lessons: 6, Untriaged: 1, Leaking: 1, SilentGates: 1,
		Gates: []string{"guard-bash", "prwait", "gitpush"},
	}
	g.Refusals = make([][]float64, len(g.Gates))
	for i := range g.Refusals {
		g.Refusals[i] = make([]float64, weeks)
	}
	for w := 0; w < weeks; w++ {
		g.Weeks = append(g.Weeks, week.AddDate(0, 0, -7*(weeks-1-w)).Unix())
		g.RecStated = append(g.RecStated, float64((w*5+3)%4))
		g.RecInferred = append(g.RecInferred, float64((w*3+1)%3))
		for i := range g.Gates {
			g.Refusals[i][w] = float64((w*(i+2) + 3*i) % 7 * (w + 1) / 4)
		}
	}
	g.ThisWeek, g.LastWeek = 14, 9
	g.Landings = []model.Landing{
		{At: g.Weeks[3] + 86400, Lesson: "token-in-a-url"},
		{At: g.Weeks[6] + 3*86400, Lesson: "pushed-to-the-default-branch"},
		{At: g.Weeks[8] + 2*86400, Lesson: "retry-without-backoff"},
	}
	g.Rows = []model.GuardLesson{
		{Name: "pushed-to-the-default-branch", Decision: "gate", GateText: "pre-push hook refuses the default branch", Total: 5, Dated: 5, Last: "2029-12-02", After: 1, Named: []string{"gitpush"},
			Lines: []model.RecLine{{Date: "2029-11-20", Text: "pushed to main by hand"}, {Date: "2029-12-02", Text: "pushed again after the hook landed"}}},
		{Name: "token-in-a-url", Decision: "gate", GateText: "guard-bash refuses a token in a command line", Total: 3, Dated: 3, Last: "2029-10-11", After: 0, Named: []string{"guard-bash"}},
		{Name: "retry-without-backoff", Decision: "gate", GateText: "a retry helper with jitter", Total: 2, Dated: 2, Last: "2029-09-04", After: 0, Silent: true, Named: []string{"prwait"}},
		{Name: "wrong-timezone-assumed", Decision: "pending", GateText: "gate to be written", Total: 4, Dated: 3, Inferred: 1, Undated: 1, Last: "2029-12-20"},
		{Name: "stale-clone-reused", Decision: "no-gate", GateText: "a judgement call, no gate can exist", Total: 2, Dated: 2, Last: "2029-08-15"},
		{Name: "unchecked-exit-code", Decision: "untriaged", Total: 1, Undated: 1},
	}
	return g
}
