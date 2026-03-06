package webdav

import (
	"io"
	"net/http"
	"testing"
)

func TestE2EHistoryVersions(t *testing.T) {
	_, addr := newTestTransport(t)

	versions := []string{"version-1", "version-2", "version-3"}

	// PUT 3 versions
	for _, v := range versions {
		req, _ := http.NewRequest("PUT", addr+"/mem/test.md", io.NopCloser(stringReader(v)))
		req.ContentLength = int64(len(v))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("PUT %s: %v", v, err)
		}
		resp.Body.Close()
		if resp.StatusCode >= 400 {
			t.Fatalf("PUT %s status: %d", v, resp.StatusCode)
		}
	}

	// GET current should be v3
	resp, err := http.Get(addr + "/mem/test.md")
	if err != nil {
		t.Fatalf("GET current: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "version-3" {
		t.Fatalf("current: got %q, want %q", body, "version-3")
	}

	// GET HEAD~1 should be v2
	resp, err = http.Get(addr + "/.history/HEAD~1/mem/test.md")
	if err != nil {
		t.Fatalf("GET HEAD~1: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "version-2" {
		t.Fatalf("HEAD~1: got %q, want %q", body, "version-2")
	}

	// GET HEAD~2 should be v1
	resp, err = http.Get(addr + "/.history/HEAD~2/mem/test.md")
	if err != nil {
		t.Fatalf("GET HEAD~2: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "version-1" {
		t.Fatalf("HEAD~2: got %q, want %q", body, "version-1")
	}

	// DELETE
	req, _ := http.NewRequest("DELETE", addr+"/mem/test.md", http.NoBody)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("DELETE: %v", err)
	}
	resp.Body.Close()

	// Verify 404
	resp, err = http.Get(addr + "/mem/test.md")
	if err != nil {
		t.Fatalf("GET after delete: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("expected 404 after delete, got %d", resp.StatusCode)
	}
}

func TestE2EReadyChannel(t *testing.T) {
	_, addr := newTestTransport(t)
	if addr == "" {
		t.Fatal("no address received")
	}

	// Server should be serving
	resp, err := http.Get(addr + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	resp.Body.Close()
	// Root should return 207 (PROPFIND) or 200 or 405 — not connection refused
}
