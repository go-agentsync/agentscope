package clones

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/go-gitsafe/gitsafe/clonestate"
)

// The cost of a pass over a real workspace is measured, not guessed:
//
//	AGENTSCOPE_CLONES_ROOT=$HOME/Documents/VCS/GIT/localhost go test ./clones -run xxx -bench Pass -benchtime 5x
//
// Cold is a first pass (an empty cache: five git processes per repository); warm
// is a pass that the cache answers while the repositories' HEAD, index, reflog,
// FETCH_HEAD and packed refs have not changed. Skipped when no root is named.
func benchRoot(b *testing.B) string {
	root := os.Getenv("AGENTSCOPE_CLONES_ROOT")
	if root == "" {
		b.Skip("AGENTSCOPE_CLONES_ROOT names no workspace")
	}
	return root
}

func BenchmarkPassCold(b *testing.B) {
	root := benchRoot(b)
	b.ReportAllocs()
	var total int
	var last time.Duration
	for i := 0; i < b.N; i++ {
		e := New(root, "root") // a fresh engine: an empty cache
		v := e.View(context.Background())
		total, last = v.Total, time.Duration(v.ElapsedMs)*time.Millisecond
	}
	b.ReportMetric(float64(total), "repos")
	b.ReportMetric(last.Seconds(), "s/pass")
}

func BenchmarkPassWarm(b *testing.B) {
	root := benchRoot(b)
	e := New(root, "root")
	e.Opt.Cache = &clonestate.Cache{MaxAge: time.Hour}
	e.View(context.Background()) // fills the cache
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.View(context.Background())
	}
}
