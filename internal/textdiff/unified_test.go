package textdiff

import (
	"fmt"
	"strings"
	"testing"
)

func TestUnifiedOmitsEmptyHunkForIdenticalFiles(t *testing.T) {
	diff := Unified("from.txt", "to.txt", []byte("same\n"), []byte("same\n"))
	if strings.Contains(diff, "@@") {
		t.Fatalf("expected header-only diff, got %q", diff)
	}
	if !strings.HasPrefix(diff, "--- from.txt\n+++ to.txt\n") {
		t.Fatalf("unexpected diff header: %q", diff)
	}
}

func TestShouldUseReplacementDiff(t *testing.T) {
	a := make([]string, 2001)
	b := make([]string, 2001)
	for i := range a {
		a[i] = fmt.Sprintf("a-%04d\n", i)
		b[i] = fmt.Sprintf("b-%04d\n", i)
	}
	if !shouldUseReplacementDiff(a, b) {
		t.Fatalf("expected replacement diff guard for %d x %d lines", len(a), len(b))
	}
}

func TestUnifiedWithStatusReportsDegradedReplacementDiff(t *testing.T) {
	var from strings.Builder
	var to strings.Builder
	for i := 0; i < 2001; i++ {
		fmt.Fprintf(&from, "a-%04d\n", i)
		fmt.Fprintf(&to, "b-%04d\n", i)
	}

	diff, degraded := UnifiedWithStatus("from.txt", "to.txt", []byte(from.String()), []byte(to.String()))
	if !degraded {
		t.Fatal("expected degraded diff")
	}
	if !strings.Contains(diff, "-a-0000") || !strings.Contains(diff, "+b-0000") {
		snippet := diff
		if len(snippet) > 120 {
			snippet = snippet[:120]
		}
		t.Fatalf("expected replacement diff body, got %q", snippet)
	}
}
