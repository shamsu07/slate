package action

import (
	"encoding/json"
	"testing"

	"github.com/shxms/slate/internal/state"
)

func TestMarshalAuditJSONTruncationStaysValidJSON(t *testing.T) {
	input := map[string]string{
		"content": string(make([]byte, maxAuditJSONBytes)),
	}

	got := marshalAuditJSON(input)
	if got == "" {
		t.Fatal("expected non-empty JSON")
	}

	var decoded map[string]any
	if err := json.Unmarshal([]byte(got), &decoded); err != nil {
		t.Fatalf("marshalAuditJSON produced invalid JSON: %v", err)
	}
	if decoded["truncated"] != true {
		t.Fatalf("expected truncated marker, got %v", decoded["truncated"])
	}
	if _, ok := decoded["preview"]; !ok {
		t.Fatal("expected preview field")
	}
}

func TestStatusForPathError(t *testing.T) {
	if got := statusForPathError(state.ErrNotFound); got != "not_found" {
		t.Fatalf("statusForPathError(not found) = %q", got)
	}
	if got := statusForPathError(state.ErrPathInvalid); got != "invalid_path" {
		t.Fatalf("statusForPathError(invalid path) = %q", got)
	}
	if got := statusForPathError(ErrInvalid); got != "error" {
		t.Fatalf("statusForPathError(other) = %q", got)
	}
}
