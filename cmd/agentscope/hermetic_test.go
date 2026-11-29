package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/go-agentsync/agentscope/budget"
)

// TestMain points the REST budget view at an empty directory, so no test reads
// the real call ledger or the real token file, and none reaches GitHub.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "agentscope-hermetic")
	if err != nil {
		panic(err)
	}
	budgetConfig = budget.Config{LedgerPath: filepath.Join(dir, "calls.jsonl"), TokenFile: filepath.Join(dir, "none")}
	toolsBin = func() string { return filepath.Join(dir, "bin") }  // absent: nothing scanned, nothing asked
	clonesRoot = func() string { return filepath.Join(dir, "ws") } // absent: no git is run
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
