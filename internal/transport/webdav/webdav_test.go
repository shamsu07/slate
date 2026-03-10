package webdav

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/shxms/slate/internal/provider"
	"github.com/shxms/slate/internal/provider/memory"
	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/internal/vfs"
	"github.com/shxms/slate/pkg/config"
)

func newTestTransport(t *testing.T) (*Transport, string) {
	t.Helper()
	e, err := state.Open(":memory:")
	if err != nil {
		t.Fatalf("open engine: %v", err)
	}
	t.Cleanup(func() { e.Close() })

	mem := memory.New(e)
	providers := map[string]provider.Provider{
		mem.Prefix(): mem,
	}
	v := vfs.New(e, "base", providers)

	tr := New(v, e, config.DefaultConfig(), "127.0.0.1:0")

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	go func() {
		tr.Serve(ctx)
	}()

	// Wait for listener to be ready
	var addr string
	for i := 0; i < 100; i++ {
		time.Sleep(5 * time.Millisecond)
		a := tr.Addr()
		if a != "127.0.0.1:0" {
			addr = fmt.Sprintf("http://%s", a)
			break
		}
	}
	if addr == "" {
		t.Fatal("server did not start in time")
	}
	return tr, addr
}

func TestWebDAVPutGet(t *testing.T) {
	_, addr := newTestTransport(t)

	// PUT a file
	req, _ := http.NewRequest("PUT", addr+"/mem/test.md", http.NoBody)
	req.Body = io.NopCloser(stringReader("hello world"))
	req.ContentLength = 11
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PUT: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		t.Fatalf("PUT status: %d", resp.StatusCode)
	}

	// GET the file
	resp, err = http.Get(addr + "/mem/test.md")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "hello world" {
		t.Fatalf("got %q, want %q", body, "hello world")
	}
}

func TestWebDAVDelete(t *testing.T) {
	_, addr := newTestTransport(t)

	// Create file
	req, _ := http.NewRequest("PUT", addr+"/mem/del.md", io.NopCloser(stringReader("data")))
	req.ContentLength = 4
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PUT: %v", err)
	}
	resp.Body.Close()

	// Delete it
	req, _ = http.NewRequest("DELETE", addr+"/mem/del.md", http.NoBody)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("DELETE: %v", err)
	}
	resp.Body.Close()

	// Verify gone
	resp, err = http.Get(addr + "/mem/del.md")
	if err != nil {
		t.Fatalf("GET after delete: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("expected 404, got %d", resp.StatusCode)
	}
}

func TestWebDAVOverwrite(t *testing.T) {
	_, addr := newTestTransport(t)

	// Write v1
	req, _ := http.NewRequest("PUT", addr+"/mem/f.md", io.NopCloser(stringReader("v1")))
	req.ContentLength = 2
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PUT v1: %v", err)
	}
	resp.Body.Close()

	// Write v2
	req, _ = http.NewRequest("PUT", addr+"/mem/f.md", io.NopCloser(stringReader("v2")))
	req.ContentLength = 2
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PUT v2: %v", err)
	}
	resp.Body.Close()

	// Read should give v2
	resp, err = http.Get(addr + "/mem/f.md")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "v2" {
		t.Fatalf("got %q, want %q", body, "v2")
	}
}

func TestWebDAVHistory(t *testing.T) {
	_, addr := newTestTransport(t)

	// Write two versions
	req, _ := http.NewRequest("PUT", addr+"/mem/f.md", io.NopCloser(stringReader("v1")))
	req.ContentLength = 2
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PUT v1: %v", err)
	}
	resp.Body.Close()

	req, _ = http.NewRequest("PUT", addr+"/mem/f.md", io.NopCloser(stringReader("v2")))
	req.ContentLength = 2
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PUT v2: %v", err)
	}
	resp.Body.Close()

	// Read HEAD~1 (should be v1)
	resp, err = http.Get(addr + "/.history/HEAD~1/mem/f.md")
	if err != nil {
		t.Fatalf("GET history: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "v1" {
		t.Fatalf("history got %q, want %q", body, "v1")
	}
}

func TestWebDAVModTime(t *testing.T) {
	_, addr := newTestTransport(t)

	before := time.Now().Add(-1 * time.Second)

	// PUT a file
	req, _ := http.NewRequest("PUT", addr+"/mem/mtime.md", io.NopCloser(stringReader("hello")))
	req.ContentLength = 5
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PUT: %v", err)
	}
	resp.Body.Close()

	after := time.Now().Add(1 * time.Second)

	// HEAD to get Last-Modified
	resp, err = http.Head(addr + "/mem/mtime.md")
	if err != nil {
		t.Fatalf("HEAD: %v", err)
	}
	resp.Body.Close()

	lm := resp.Header.Get("Last-Modified")
	if lm == "" {
		t.Fatal("no Last-Modified header")
	}

	modTime, err := http.ParseTime(lm)
	if err != nil {
		t.Fatalf("parse Last-Modified %q: %v", lm, err)
	}

	if modTime.Before(before) || modTime.After(after) {
		t.Fatalf("Last-Modified %v not between %v and %v", modTime, before, after)
	}
}

func TestWebDAVMkcolRejectsUnsupportedEmptyDirectory(t *testing.T) {
	_, addr := newTestTransport(t)

	req, _ := http.NewRequest("MKCOL", addr+"/mem/empty", http.NoBody)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("MKCOL: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode < 400 {
		t.Fatalf("expected MKCOL failure for unsupported empty directory, got %d", resp.StatusCode)
	}
}

func TestWebDAVRejectsNonLoopbackHostHeader(t *testing.T) {
	_, addr := newTestTransport(t)

	req, _ := http.NewRequest("GET", addr+"/mem/test.md", http.NoBody)
	req.Host = "evil.example"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET with hostile host: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for hostile host header, got %d", resp.StatusCode)
	}
}

func TestWebDAVRejectsNonLoopbackOrigin(t *testing.T) {
	_, addr := newTestTransport(t)

	req, _ := http.NewRequest("GET", addr+"/mem/test.md", http.NoBody)
	req.Header.Set("Origin", "https://evil.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET with hostile origin: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for hostile origin, got %d", resp.StatusCode)
	}
}

func TestWebDAVDeleteDirectoryRecursively(t *testing.T) {
	_, addr := newTestTransport(t)

	for path, body := range map[string]string{
		"/mem/dir/a.txt":     "a",
		"/mem/dir/sub/b.txt": "b",
	} {
		req, _ := http.NewRequest("PUT", addr+path, io.NopCloser(stringReader(body)))
		req.ContentLength = int64(len(body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("PUT %s: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode >= 400 {
			t.Fatalf("PUT %s status: %d", path, resp.StatusCode)
		}
	}

	req, _ := http.NewRequest("DELETE", addr+"/mem/dir", http.NoBody)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("DELETE dir: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		t.Fatalf("DELETE dir status: %d", resp.StatusCode)
	}

	resp, err = http.Get(addr + "/mem/dir/sub/b.txt")
	if err != nil {
		t.Fatalf("GET deleted child: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected deleted child to be gone, got %d", resp.StatusCode)
	}
}

func TestWebDAVRenameDirectory(t *testing.T) {
	_, addr := newTestTransport(t)

	req, _ := http.NewRequest("PUT", addr+"/mem/old/sub/file.txt", io.NopCloser(stringReader("rename me")))
	req.ContentLength = int64(len("rename me"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PUT: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		t.Fatalf("PUT status: %d", resp.StatusCode)
	}

	req, _ = http.NewRequest("MOVE", addr+"/mem/old", http.NoBody)
	req.Header.Set("Destination", addr+"/mem/new")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("MOVE: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		t.Fatalf("MOVE status: %d", resp.StatusCode)
	}

	resp, err = http.Get(addr + "/mem/old/sub/file.txt")
	if err != nil {
		t.Fatalf("GET old path: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected old path gone, got %d", resp.StatusCode)
	}

	resp, err = http.Get(addr + "/mem/new/sub/file.txt")
	if err != nil {
		t.Fatalf("GET new path: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "rename me" {
		t.Fatalf("unexpected renamed content: %q", body)
	}
}

type stringReaderImpl struct {
	s string
	i int
}

func stringReader(s string) *stringReaderImpl {
	return &stringReaderImpl{s: s}
}

func (r *stringReaderImpl) Read(p []byte) (int, error) {
	if r.i >= len(r.s) {
		return 0, io.EOF
	}
	n := copy(p, r.s[r.i:])
	r.i += n
	return n, nil
}
