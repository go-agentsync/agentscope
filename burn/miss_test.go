package burn

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func missReport(turns []Turn) *Report {
	s := &FileSummary{Session: "s1", Turns: turns}
	return Build([]*FileSummary{s}, time.Unix(0, 0), time.Unix(1<<31, 0), Stats{})
}

func TestGapBucketBoundaries(t *testing.T) {
	for _, c := range []struct {
		gap  int64
		want int
	}{{0, 0}, {299, 0}, {300, 1}, {3600, 1}, {3601, 2}, {86400, 2}} {
		if got := gapBucket(c.gap); got != c.want {
			t.Errorf("gapBucket(%d) = %d, want %d", c.gap, got, c.want)
		}
	}
}

func TestIsMissThresholds(t *testing.T) {
	cases := []struct {
		name string
		t    Turn
		want bool
	}{
		{"half written", Turn{CW5: 50_000, CR: 50_000}, true},
		{"just under half", Turn{CW5: 49_999, CR: 50_001}, false},
		{"one hour writes count", Turn{CW1: 60_000, CR: 10_000}, true},
		{"input counts in the prompt", Turn{In: 50_000, CW5: 50_000}, true},
		{"below the floor", Turn{CW5: 4_999}, false},
		{"at the floor", Turn{CW5: 5_000}, true},
		{"empty", Turn{}, false},
	}
	for _, c := range cases {
		if got := isMiss(c.t); got != c.want {
			t.Errorf("%s: isMiss = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestCacheMissBucketsAndSplit(t *testing.T) {
	r := missReport([]Turn{
		{T: 1000, CW5: 90_000},             // first turn: no gap, never a miss
		{T: 1100, CW5: 60_000, CR: 20_000}, // gap 100 s: short
		{T: 1100 + 600, CW1: 70_000, CR: 10_000},
		{T: 1700 + 7200, CW5: 30_000, CW1: 30_000},
		{T: 8900 + 60, CW5: 100, CR: 80_000}, // not a miss
	})
	b := r.Miss.Buckets
	if len(b) != 3 {
		t.Fatalf("buckets = %d", len(b))
	}
	if b[0].Turns != 1 || b[0].CW5 != 60_000 || b[0].CW1 != 0 {
		t.Errorf("short bucket %+v", b[0])
	}
	if b[1].Turns != 1 || b[1].CW5 != 0 || b[1].CW1 != 70_000 || b[1].Weighted != 140_000 {
		t.Errorf("mid bucket %+v", b[1])
	}
	if b[2].Turns != 1 || b[2].CW5 != 30_000 || b[2].CW1 != 30_000 || b[2].Weighted != 30_000*1.25+30_000*2 {
		t.Errorf("long bucket %+v", b[2])
	}
}

func TestCacheMissVerdictPays(t *testing.T) {
	// One 1 h write of 100k costs a 75k premium; a 10 min gap that reads 200k saves
	// 200k*(1.25-0.1) = 230k.
	r := missReport([]Turn{
		{T: 0, CW1: 100_000},
		{T: 600, CR: 200_000},
	})
	m := r.Miss
	if m.CW1 != 100_000 || m.CW1Weighted != 200_000 || m.Premium != 75_000 {
		t.Errorf("1h writes: %+v", m)
	}
	if m.MidTurns != 1 || m.MidRead != 200_000 || m.Rewrite != 250_000 || m.Actual != 20_000 || m.Saved != 230_000 {
		t.Errorf("mid gap: %+v", m)
	}
	if m.Net != 155_000 || !m.Pays() {
		t.Errorf("net = %v pays = %v", m.Net, m.Pays())
	}
	if v := m.Verdict(); !strings.Contains(v, "may pay (upper bound)") || !strings.Contains(v, "155k") {
		t.Errorf("verdict %q", v)
	}
}

func TestCacheMissVerdictDoesNotPay(t *testing.T) {
	// Big 1 h writes, and every gap is under 5 minutes or over an hour: nothing saved.
	r := missReport([]Turn{
		{T: 0, CW1: 100_000},
		{T: 60, CW1: 100_000, CR: 100_000},
		{T: 60 + 7200, CR: 300_000},
	})
	m := r.Miss
	if m.MidTurns != 0 || m.Saved != 0 || m.Net >= 0 || m.Pays() {
		t.Errorf("should not pay: %+v", m)
	}
	if v := m.Verdict(); !strings.Contains(v, "does NOT pay") || !strings.Contains(v, "-150k") {
		t.Errorf("verdict %q", v)
	}
}

func TestCacheMissOneHourWriteAfterTheReadIsNotCredited(t *testing.T) {
	// The 1h entry is written after the 10 minute gap: the read cannot have hit it.
	r := missReport([]Turn{
		{T: 0, CW5: 100_000},
		{T: 600, CR: 100_000},
		{T: 700, CW1: 100_000},
	})
	if r.Miss.MidTurns != 0 || r.Miss.MidRead != 0 {
		t.Errorf("credited a read before any 1h write: %+v", r.Miss)
	}
}

func TestCacheMissNegativeGapIsSkipped(t *testing.T) {
	// A turn stamped before its predecessor has no gap: it is in no bucket.
	r := missReport([]Turn{
		{T: 1000, CW1: 10_000},
		{T: 500, CW5: 60_000, CR: 1_000},
	})
	for i, b := range r.Miss.Buckets {
		if b.Turns != 0 {
			t.Errorf("bucket %d counted a negative gap: %+v", i, b)
		}
	}
}

func TestCacheMissNeedsOneHourWrites(t *testing.T) {
	// A transcript that never wrote a 1 h entry did not rely on it: its 10 minute
	// gap is not credited to the 1 h lifetime.
	r := missReport([]Turn{
		{T: 0, CW5: 100_000},
		{T: 600, CR: 100_000},
	})
	if r.Miss.MidTurns != 0 || r.Miss.MidRead != 0 {
		t.Errorf("credited a 5m-only transcript: %+v", r.Miss)
	}
}

func TestCacheMissNoOneHourWritesVerdict(t *testing.T) {
	r := missReport([]Turn{{T: 0, CW5: 10_000}, {T: 10, CR: 10_000}})
	if v := r.Miss.Verdict(); !strings.Contains(v, "nothing to judge") {
		t.Errorf("verdict %q", v)
	}
}

func TestCacheMissWindowAndOrder(t *testing.T) {
	// The previous turn may lie before the window: the gap is still measured to it.
	s := &FileSummary{Session: "s1", Turns: []Turn{
		{T: 100, CW1: 50_000},
		{T: 1000, CW1: 60_000, CR: 1_000}, // inside, gap 900 s
		{T: 900, CW1: 60_000},             // out of order: negative gap, ignored
	}}
	r := Build([]*FileSummary{s}, time.Unix(500, 0), time.Unix(2000, 0), Stats{})
	if r.Miss.Buckets[1].Turns != 1 || r.Miss.CW1 != 120_000 {
		t.Errorf("window: %+v", r.Miss)
	}
}

func TestRenderMissSection(t *testing.T) {
	r := missReport([]Turn{{T: 0, CW1: 100_000}, {T: 600, CW1: 80_000, CR: 5_000}})
	var out bytes.Buffer
	Render(&out, r, 5)
	got := out.String()
	for _, want := range []string{"CACHE MISS", "gap < 5 min", "gap 5-60 min", "gap > 60 min", "1h cache lifetime", "premium"} {
		if !strings.Contains(got, want) {
			t.Errorf("render lacks %q", want)
		}
	}
}
