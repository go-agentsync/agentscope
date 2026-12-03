package burn

import "fmt"

// Gap buckets, in seconds between a turn and the previous turn of the same
// transcript: the 5 minute cache lifetime and the 1 hour one.
const (
	GapShort = 5 * 60
	GapLong  = 60 * 60
)

// MissShare is the part of a turn's prompt that must be cache writes for the turn
// to count as a cache miss, and MissMin the smallest write that counts: a first
// turn of a conversation writes all of a small prompt and says nothing about a TTL.
const (
	MissShare = 0.5
	MissMin   = 5_000
)

// MissBucket is the cache misses whose gap since the previous turn fell in one
// range.
type MissBucket struct {
	Gap      string  `json:"gap"`
	Turns    int64   `json:"turns"`
	CW5      int64   `json:"cache_write_5m"`
	CW1      int64   `json:"cache_write_1h"`
	Weighted float64 `json:"weighted"`
}

// CacheMiss says whether the 1 hour cache lifetime pays for itself. A miss is a turn
// whose cache writes are at least MissShare of its prompt (and MissMin tokens)
// after a gap; the buckets split them by gap and by lifetime written. The verdict
// compares what 1 hour writes cost over 5 minute ones with what the gaps of 5 to 60
// minutes would have cost as full rewrites under the 5 minute lifetime.
type CacheMiss struct {
	Buckets []MissBucket `json:"buckets"`
	// CW1 is every 1 hour write of the window and CW1Weighted its cost; Premium is
	// the part above what the same tokens cost as 5 minute writes.
	CW1         int64   `json:"cache_write_1h"`
	CW1Weighted float64 `json:"cache_write_1h_weighted"`
	Premium     float64 `json:"premium_over_5m"`
	// MidTurns and MidRead are the turns after a gap of 5 to 60 minutes, in a
	// transcript that writes 1 hour entries, and the cache tokens they read. Under
	// the 5 minute lifetime those reads would have been writes: Rewrite is their cost
	// so, Actual the cost as read, Saved the difference.
	MidTurns int64   `json:"turns_gap_5_60min"`
	MidRead  int64   `json:"cache_read_gap_5_60min"`
	Rewrite  float64 `json:"rewrite_cost_5m_ttl"`
	Actual   float64 `json:"actual_read_cost"`
	Saved    float64 `json:"saved"`
	// Net is Saved minus Premium: positive when the 1 hour lifetime paid.
	Net float64 `json:"net"`
}

// Pays is whether the 1 hour lifetime saved more than its extra write cost.
func (m CacheMiss) Pays() bool { return m.Net > 0 }

var missNames = [3]string{"gap < 5 min", "gap 5-60 min", "gap > 60 min"}

func gapBucket(gap int64) int {
	switch {
	case gap < GapShort:
		return 0
	case gap <= GapLong:
		return 1
	}
	return 2
}

// isMiss says whether t is a turn that rewrote most of its prompt.
func isMiss(t Turn) bool {
	cw := t.CW5 + t.CW1
	prompt := t.In + cw + t.CR
	return cw >= MissMin && float64(cw) >= MissShare*float64(prompt)
}

// foldMiss adds one transcript's turns, those inside in(), to m.
func (m *CacheMiss) foldMiss(turns []Turn, in func(int64) bool) {
	if m.Buckets == nil {
		m.Buckets = make([]MissBucket, len(missNames))
		for i, n := range missNames {
			m.Buckets[i].Gap = n
		}
	}
	writes1h := false // a 1h entry was written at or before this turn
	for i, t := range turns {
		if t.CW1 > 0 {
			writes1h = true
		}
		if !in(t.T) {
			continue
		}
		m.CW1 += t.CW1
		if i == 0 {
			continue // no previous turn, no gap
		}
		gap := t.T - turns[i-1].T
		if gap < 0 {
			continue
		}
		b := gapBucket(gap)
		if isMiss(t) {
			mb := &m.Buckets[b]
			mb.Turns++
			mb.CW5 += t.CW5
			mb.CW1 += t.CW1
			mb.Weighted += float64(t.CW5)*WCW5 + float64(t.CW1)*WCW1
		}
		if b == 1 && writes1h {
			m.MidTurns++
			m.MidRead += t.CR
		}
	}
}

// finish computes the money fields once every transcript is folded.
func (m *CacheMiss) finish() {
	if m.Buckets == nil {
		m.Buckets = make([]MissBucket, len(missNames))
		for i, n := range missNames {
			m.Buckets[i].Gap = n
		}
	}
	m.CW1Weighted = float64(m.CW1) * WCW1
	m.Premium = float64(m.CW1) * (WCW1 - WCW5)
	m.Rewrite = float64(m.MidRead) * WCW5
	m.Actual = float64(m.MidRead) * WCR
	m.Saved = m.Rewrite - m.Actual
	m.Net = m.Saved - m.Premium
}

// Verdict is the one line the report ends the section with.
func (m CacheMiss) Verdict() string {
	if m.CW1 == 0 && m.MidRead == 0 {
		return "no 1 hour cache writes in the window: nothing to judge"
	}
	word := "does NOT pay"
	if m.Pays() {
		word = "may pay (upper bound)"
	}
	return fmt.Sprintf("1h cache lifetime %s: saved %s weighted (reads of gaps 5-60 min that 5m would have rewritten) vs premium %s (1h writes over 5m rate), net %s",
		word, signedNum(m.Saved), signedNum(m.Premium), signedNum(m.Net))
}

// signedNum is Num for a value that may be negative.
func signedNum(f float64) string {
	if f < 0 {
		return "-" + Num(int64(-f))
	}
	return Num(int64(f))
}
