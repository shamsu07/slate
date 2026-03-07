package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/shxms/slate/internal/daemon"
	"github.com/shxms/slate/pkg/config"
)

func resolveRuntimeStatus(cfg config.Config) (statusOutput, error) {
	out, err := loadRuntimeStatus(cfg)
	if err != nil {
		return out, err
	}
	if out.URL != "" {
		out.HealthPath = strings.TrimSuffix(out.URL, "/") + "/_api/v1/health"
		probeDaemonHealth(&out)
	}
	return out, nil
}

func loadRuntimeStatus(cfg config.Config) (statusOutput, error) {
	out := statusOutput{
		Version:          config.Version,
		MountRequired:    false,
		SlateDir:         cfg.SlateDir,
		DBPath:           cfg.DBPath(),
		ConfigPath:       cfg.ConfigPath(),
		PIDPath:          cfg.PIDPath(),
		WebDAVPort:       cfg.WebDAVPort,
		AllowHTTPActions: cfg.AllowHTTPActions,
		ActionPolicy:     cfg.ActionPolicy,
	}

	data, err := os.ReadFile(cfg.PIDPath())
	if err != nil {
		if os.IsNotExist(err) {
			_ = cleanupRuntimeFiles(cfg)
			return out, nil
		}
		return out, err
	}
	out.PIDFilePresent = true

	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		_ = cleanupRuntimeFiles(cfg)
		return out, nil
	}

	proc, err := os.FindProcess(pid)
	if err != nil || proc.Signal(syscall.Signal(0)) != nil {
		_ = cleanupRuntimeFiles(cfg)
		return out, nil
	}

	out.Running = true
	out.PID = pid

	statusData, err := os.ReadFile(daemonStatusPath(cfg.SlateDir))
	if err == nil {
		out.StatusFileExists = true
		var info daemon.StatusInfo
		if json.Unmarshal(statusData, &info) == nil {
			out.URL = info.URL
			out.MountPoint = info.MountPoint
			out.MountStatus = info.MountStatus
			out.MountRequired = info.MountRequired
			out.MountError = info.MountError
			out.ReadyAt = info.ReadyAt
		}
	}
	if out.URL == "" {
		out.URL = defaultDaemonURL(cfg.WebDAVPort)
	}

	return out, nil
}

func preferredDaemonURL(cfg config.Config) string {
	out, err := loadRuntimeStatus(cfg)
	if err != nil {
		return defaultDaemonURL(cfg.WebDAVPort)
	}
	if out.URL == "" {
		return defaultDaemonURL(cfg.WebDAVPort)
	}
	return strings.TrimSuffix(out.URL, "/")
}

func defaultDaemonURL(port int) string {
	return fmt.Sprintf("http://127.0.0.1:%d", port)
}

func daemonStatusPath(slateDir string) string {
	return filepath.Join(slateDir, "status.json")
}

func cleanupRuntimeFiles(cfg config.Config) error {
	if err := os.Remove(cfg.PIDPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Remove(daemonStatusPath(cfg.SlateDir)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func probeDaemonHealth(out *statusOutput) {
	client := &http.Client{Timeout: 750 * time.Millisecond}
	resp, err := client.Get(out.HealthPath)
	if err != nil {
		out.HealthError = err.Error()
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		out.HealthError = fmt.Sprintf("health returned %d", resp.StatusCode)
		return
	}

	var payload struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		out.HealthError = fmt.Sprintf("health decode failed: %v", err)
		return
	}

	out.Reachable = true
	if payload.Status == "" {
		out.HealthState = "ok"
		return
	}
	out.HealthState = payload.Status
}
