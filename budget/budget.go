// Package budget builds the REST budget view: how much of GitHub's REST quota
// is left, until when, and who spent it. agentscope reads and never spends:
// the only things read are the call ledger (a local file, ghbudget.ReadLedger)
// and, at most once per MinInterval per token and only when the ledger holds
// no fresher reading, GET /rate_limit, which GitHub does not count against the
// limit. No other endpoint is ever requested.
//
// A token is read only to be sent in the Authorization header and fingerprinted;
// it is never kept, logged, or put in the view.
package budget

import (
	"context"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-agentsync/agentscope/model"
	"github.com/go-gitsafe/gitsafe/ghauth"
	"github.com/go-gitsafe/gitsafe/ghbudget"
)

// MinInterval is the least time between two GET /rate_limit of one token.
const MinInterval = 60 * time.Second

// Window is how far back the ledger is attributed.
const Window = time.Hour

// MaxLedger bounds what is read of the ledger.
const MaxLedger = 1 << 20

// APIBase is GitHub's REST root.
const APIBase = "https://api.github.com"

// Config is where the engine reads. Zero values take the defaults.
type Config struct {
	LedgerPath string // default ghbudget.DefaultLedgerPath()
	TokenFile  string // default ghauth.DefaultPath()
	Base       string // default APIBase
	Client     *http.Client
	Now        func() time.Time
}

// Engine builds the view.
type Engine struct {
	cfg Config

	mu    sync.Mutex
	last  time.Time                              // the last /rate_limit attempt
	rpc   map[string]map[string]ghbudget.Reading // fingerprint -> resource -> reading
	rpcEr string
}

// New returns an engine over cfg.
func New(cfg Config) *Engine {
	if cfg.LedgerPath == "" {
		cfg.LedgerPath = ghbudget.DefaultLedgerPath()
	}
	if cfg.TokenFile == "" {
		cfg.TokenFile = ghauth.DefaultPath()
	}
	if cfg.Base == "" {
		cfg.Base = APIBase
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 10 * time.Second}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Engine{cfg: cfg, rpc: map[string]map[string]ghbudget.Reading{}}
}

// View reads the ledger and, when due, /rate_limit, and returns the view.
func (e *Engine) View(ctx context.Context) *model.Budget {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.cfg.Now()
	v := &model.Budget{At: now.Unix()}

	var calls []ghbudget.Call
	var torn int
	ledgerErr := ""
	if e.cfg.LedgerPath == "" {
		ledgerErr = "no ledger path (no home directory)"
	} else {
		var err error
		calls, torn, err = ghbudget.ReadLedger(e.cfg.LedgerPath, now.Add(-Window), MaxLedger)
		if err != nil {
			ledgerErr = "ledger unreadable"
			calls = nil
		}
	}
	v.Torn = torn

	// The token: read only to fingerprint it and to ask /rate_limit.
	fp, tokenErr := "", ""
	token, err := ghauth.Read(e.cfg.TokenFile)
	if err != nil {
		tokenErr = "no readable token file"
	} else {
		fp = ghbudget.Fingerprint(token)
		e.poll(ctx, now, calls, fp, token)
	}

	// Rows: per fingerprint and resource, the newer of the ledger and /rate_limit.
	type key struct{ fp, res string }
	best := map[key]ghbudget.Reading{}
	sec := map[string]time.Time{}
	toks := map[string]bool{}
	for _, c := range calls {
		if c.Token == "" {
			continue
		}
		toks[c.Token] = true
		if c.Secondary && c.At.After(sec[c.Token]) {
			sec[c.Token] = c.At
		}
	}
	if fp != "" {
		toks[fp] = true
	}
	for t := range toks {
		resources := map[string]bool{}
		for _, c := range calls {
			if c.Token == t && c.Resource != "" {
				resources[c.Resource] = true
			}
		}
		for res := range e.rpc[t] {
			resources[res] = true
		}
		for res := range resources {
			r, ok := ghbudget.Newest(calls, t, res)
			if q, have := e.rpc[t][res]; have && (!ok || q.ObservedAt.After(r.ObservedAt)) {
				r, ok = q, true
			}
			if ok {
				best[key{t, res}] = r
			}
		}
	}
	for k, r := range best {
		row := model.BudgetRow{
			Token: k.fp, Resource: k.res, Limit: r.Limit, Remaining: r.Remaining,
			Reset: r.Reset.Unix(), Observed: r.ObservedAt.Unix(), Source: r.Source,
		}
		if k.fp == fp {
			row.File = filepath.Base(e.cfg.TokenFile)
		}
		if t, ok := sec[k.fp]; ok {
			row.Secondary = t.Unix()
		}
		v.Rows = append(v.Rows, row)
	}
	sort.Slice(v.Rows, func(i, j int) bool {
		a, b := v.Rows[i], v.Rows[j]
		if a.Token != b.Token {
			return a.Token < b.Token
		}
		return a.Resource < b.Resource
	})

	// Who spent it: the ledger's attribution, summed per session and program.
	if len(calls) > 0 {
		type who struct{ s, p string }
		sum := map[who]*model.BudgetSpender{}
		for _, a := range ghbudget.Attribute(calls, now.Add(-Window), time.Time{}) {
			v.Unattributed += a.Unattributed
			v.UnattributedKnown = true
			for _, sp := range a.By {
				w := who{sp.Session, sp.Program}
				if sum[w] == nil {
					short := sp.Session
					if len(short) > 8 {
						short = short[:8]
					}
					sum[w] = &model.BudgetSpender{Session: short, Program: sp.Program}
				}
				sum[w].Calls += sp.Calls
				sum[w].Units += sp.Units
			}
		}
		for _, s := range sum {
			v.Spenders = append(v.Spenders, *s)
		}
		sort.Slice(v.Spenders, func(i, j int) bool {
			a, b := v.Spenders[i], v.Spenders[j]
			if a.Units != b.Units {
				return a.Units > b.Units
			}
			if a.Session != b.Session {
				return a.Session < b.Session
			}
			return a.Program < b.Program
		})
	}

	v.Cell = e.cell(v, ledgerErr, tokenErr, len(calls))
	return v
}

// poll asks /rate_limit when it is due: at most once per MinInterval, and only
// when the ledger holds no reading of the token younger than MinInterval.
func (e *Engine) poll(ctx context.Context, now time.Time, calls []ghbudget.Call, fp, token string) {
	if !e.last.IsZero() && now.Sub(e.last) < MinInterval {
		return
	}
	if r, ok := ghbudget.Newest(calls, fp, "core"); ok && now.Sub(r.ObservedAt) < MinInterval {
		return
	}
	e.last = now
	rs, err := ghbudget.ReadRateLimit(ctx, e.cfg.Client, e.cfg.Base, token)
	if err != nil {
		e.rpcEr = "/rate_limit unreadable"
		return
	}
	e.rpcEr = ""
	m := map[string]ghbudget.Reading{}
	for _, r := range rs {
		r.Source = ghbudget.SourceRateLimit
		m[r.Resource] = r
	}
	e.rpc[fp] = m
}

// cell says how well the view as a whole was measured.
func (e *Engine) cell(v *model.Budget, ledgerErr, tokenErr string, calls int) model.Cell {
	var why []string
	add := func(s string) {
		if s != "" {
			why = append(why, s)
		}
	}
	if len(v.Rows) == 0 {
		add(tokenErr)
		add(e.rpcEr)
		add(ledgerErr)
		if calls == 0 && ledgerErr == "" {
			add("ledger empty")
		}
		return model.Cell{State: model.NotMeasured, Reason: strings.Join(why, "; ")}
	}
	add(tokenErr)
	add(e.rpcEr)
	add(ledgerErr)
	if calls == 0 && ledgerErr == "" {
		add("ledger empty: who spent it is not measured")
	}
	if v.Torn > 0 {
		add("ledger has unreadable lines")
	}
	if len(why) == 0 {
		return model.Cell{State: model.Measured}
	}
	return model.Cell{State: model.Partial, Reason: strings.Join(why, "; ")}
}
