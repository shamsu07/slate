package subagent

import "testing"

func TestParse(t *testing.T) {
	status := Parse("/mem/session/a.md", []byte(`
# Worker
- status: in_progress
updated_at: 2026-03-07T12:00:00Z
task: investigate api
summary: reproducing the failure
result_path: /mem/results/a.md
`))

	if !status.Parsed {
		t.Fatal("expected parsed=true")
	}
	if status.Status != "in_progress" {
		t.Fatalf("expected in_progress, got %q", status.Status)
	}
	if !status.KnownStatus {
		t.Fatal("expected known status")
	}
	if status.IsComplete {
		t.Fatal("expected incomplete status")
	}
	if status.ResultPath != "/mem/results/a.md" {
		t.Fatalf("unexpected result_path: %q", status.ResultPath)
	}
}
