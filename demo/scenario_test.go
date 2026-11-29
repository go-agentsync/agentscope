package demo

import (
	"strings"
	"testing"
)

func TestNamesAreSortedAndLookupable(t *testing.T) {
	names := Names()
	if len(names) < 3 {
		t.Fatalf("names %v", names)
	}
	for i, n := range names {
		if i > 0 && names[i-1] >= n {
			t.Errorf("names not sorted: %v", names)
		}
		sc, err := Lookup(n)
		if err != nil || sc.Name != n || sc.Title == "" || len(sc.Steps()) == 0 {
			t.Errorf("Lookup(%q) = %+v, %v", n, sc, err)
		}
	}
	for _, want := range []string{"overview", "colors", "theme-lang"} {
		if _, err := Lookup(want); err != nil {
			t.Error(err)
		}
	}
}

func TestLookupNamesTheValidScenarios(t *testing.T) {
	_, err := Lookup(strings.Repeat("é", 100))
	if err == nil || !strings.Contains(err.Error(), "colors") || !strings.Contains(err.Error(), "...") {
		t.Fatalf("err = %v", err)
	}
	if _, err := Lookup(""); err == nil {
		t.Fatal("the empty name was accepted")
	}
}

func FuzzLookup(f *testing.F) {
	for _, s := range []string{"overview", "", "../../etc/passwd", "colors\x00", "θ"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		sc, err := Lookup(s)
		if err == nil && sc.Name != s {
			t.Fatalf("Lookup(%q) returned %q", s, sc.Name)
		}
		if err != nil && len(err.Error()) > 400 {
			t.Fatalf("an unbounded error of %d bytes", len(err.Error()))
		}
	})
}

func TestSnapshotIsSyntheticAndFixed(t *testing.T) {
	a, b := Snapshot("#112233", ""), Snapshot("#112233", "")
	if a.At != Epoch || !a.At.Equal(b.At) {
		t.Fatalf("clock %v", a.At)
	}
	if len(a.Sessions) != 5 || len(a.Usage.Accounts) != 2 || len(a.Leases) != 3 {
		t.Errorf("shape: %d sessions, %d accounts, %d leases", len(a.Sessions), len(a.Usage.Accounts), len(a.Leases))
	}
	if a.Usage.Accounts[0].Color != "#112233" || a.Usage.Accounts[1].Color != "" {
		t.Errorf("colours %q %q", a.Usage.Accounts[0].Color, a.Usage.Accounts[1].Color)
	}
	if series(2, 3, 1)[1][2] != series(2, 3, 1)[1][2] {
		t.Error("series is not deterministic")
	}
	for _, s := range a.Sessions {
		if !strings.HasPrefix(s.ID, "d3m0") {
			t.Errorf("session %q is not invented", s.ID)
		}
	}
}
