package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shxms/slate/pkg/config"
)

func TestDaemonLifecycleStartStopRestart(t *testing.T) {
	slateDir := t.TempDir()
	cfg := config.Config{
		SlateDir:   slateDir,
		MountPoint: filepath.Join(slateDir, "mount"),
		WebDAVPort: 0,
	}

	firstURL := runDaemonInstance(t, cfg)
	waitForRemoved(t, cfg.PIDPath())
	waitForRemoved(t, statusPath(cfg.SlateDir))

	secondURL := runDaemonInstance(t, cfg)
	waitForRemoved(t, cfg.PIDPath())
	waitForRemoved(t, statusPath(cfg.SlateDir))

	if firstURL == secondURL {
		t.Fatalf("expected restart to bind a fresh ephemeral address, got same URL %q", firstURL)
	}
}

func runDaemonInstance(t *testing.T, cfg config.Config) string {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- run(ctx, Options{Config: cfg})
	}()

	info := waitForStatusReady(t, cfg.SlateDir, errCh)
	if info.URL == "" {
		t.Fatal("expected status URL once daemon is ready")
	}
	if info.MountStatus == "" {
		t.Fatal("expected mount status once daemon is ready")
	}
	if !cfg.MountEnabled {
		if info.MountStatus != "disabled" {
			t.Fatalf("expected disabled mount status when mount mode is off, got %q", info.MountStatus)
		}
		if info.MountPoint != "" {
			t.Fatalf("expected no mount point in status when mount mode is off, got %q", info.MountPoint)
		}
		if _, err := os.Stat(cfg.MountPoint); !os.IsNotExist(err) {
			t.Fatalf("expected mount path to stay absent when mount mode is off, got err=%v", err)
		}
	}

	resp, err := http.Get(info.URL + "/_api/v1/health")
	if err != nil {
		t.Fatalf("GET health: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected health 200, got %d", resp.StatusCode)
	}

	if _, err := os.Stat(cfg.PIDPath()); err != nil {
		t.Fatalf("expected pid file while running: %v", err)
	}

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("daemon run returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("daemon did not stop within timeout")
	}

	return info.URL
}

func waitForStatusReady(t *testing.T, slateDir string, errCh <-chan error) StatusInfo {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	path := statusPath(slateDir)
	for time.Now().Before(deadline) {
		select {
		case err := <-errCh:
			t.Fatalf("daemon exited before ready: %v", err)
		default:
		}
		data, err := os.ReadFile(path)
		if err != nil {
			time.Sleep(25 * time.Millisecond)
			continue
		}
		var info StatusInfo
		if err := json.Unmarshal(data, &info); err != nil {
			t.Fatalf("decode status file: %v", err)
		}
		if info.URL != "" {
			return info
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("status file %q never became ready", path)
	return StatusInfo{}
}

func waitForRemoved(t *testing.T, path string) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("expected %q to be removed", path)
}
