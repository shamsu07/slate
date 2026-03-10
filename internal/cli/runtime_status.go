package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/shxms/slate/internal/daemon"
	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/pkg/config"
)

const (
	runtimePIDReadAttempts = 5
	runtimePIDReadDelay    = 25 * time.Millisecond
)

type runtimePIDInfo struct {
	Present bool
	PID     int
	Live    bool
	Stale   bool
}

func resolveRuntimeStatus(cfg config.Config) (statusOutput, error) {
	out, pidInfo, statusInfo, err := loadRuntimeStatus(cfg)
	if err != nil {
		return out, err
	}
	if out.URL != "" {
		out.HealthPath = strings.TrimSuffix(out.URL, "/") + "/_api/v1/health"
		probeDaemonHealth(&out)
	}
	if !out.Running && out.Reachable {
		out.Running = true
		if out.PID == 0 {
			out.PID = statusInfo.PID
		}
	}
	if shouldCleanupRuntimeFiles(out, pidInfo, statusInfo) {
		if err := cleanupRuntimeFiles(cfg); err != nil {
			return out, err
		}
		return baseStatusOutput(cfg), nil
	}
	return out, nil
}

func loadRuntimeStatus(cfg config.Config) (statusOutput, runtimePIDInfo, daemon.StatusInfo, error) {
	out := baseStatusOutput(cfg)

	statusInfo, err := readDaemonStatusInfo(cfg.SlateDir)
	if err != nil {
		return out, runtimePIDInfo{}, daemon.StatusInfo{}, err
	}
	if statusInfo.PID != 0 || statusInfo.URL != "" || statusInfo.MountStatus != "" || statusInfo.ReadyAt != "" || statusInfo.MountPoint != "" || statusInfo.MountError != "" {
		out.StatusFileExists = true
		out.URL = statusInfo.URL
		out.MountPoint = statusInfo.MountPoint
		out.MountStatus = statusInfo.MountStatus
		out.MountRequired = statusInfo.MountRequired
		out.MountError = statusInfo.MountError
		out.ReadyAt = statusInfo.ReadyAt
	}

	pidInfo, err := readRuntimePID(cfg.PIDPath())
	if err != nil {
		return out, runtimePIDInfo{}, statusInfo, err
	}
	out.PIDFilePresent = pidInfo.Present
	if pidInfo.Live {
		out.Running = true
		out.PID = pidInfo.PID
	} else if statusInfo.PID > 0 {
		live, err := processRunning(statusInfo.PID)
		if err != nil {
			return out, pidInfo, statusInfo, err
		}
		if live {
			out.Running = true
			out.PID = statusInfo.PID
		}
	}
	if out.PID == 0 && statusInfo.PID > 0 {
		out.PID = statusInfo.PID
	}
	if out.URL == "" && (out.Running || out.StatusFileExists) {
		out.URL = defaultDaemonURL(cfg.WebDAVPort)
	}

	return out, pidInfo, statusInfo, nil
}

func baseStatusOutput(cfg config.Config) statusOutput {
	directCLIAvailable, directCLINote := probeDirectCLIAvailability(cfg)
	return statusOutput{
		Version:            config.Version,
		DirectCLIAvailable: directCLIAvailable,
		DirectCLINote:      directCLINote,
		MountRequired:      false,
		SlateDir:           cfg.SlateDir,
		DBPath:             cfg.DBPath(),
		ConfigPath:         cfg.ConfigPath(),
		PIDPath:            cfg.PIDPath(),
		WebDAVPort:         cfg.WebDAVPort,
		AllowExecActions:   cfg.AllowExecActions,
		AllowHTTPActions:   cfg.AllowHTTPActions,
		ActionPolicy:       cfg.ActionPolicy,
	}
}

func readDaemonStatusInfo(slateDir string) (daemon.StatusInfo, error) {
	var info daemon.StatusInfo

	data, err := os.ReadFile(daemonStatusPath(slateDir))
	if err != nil {
		if os.IsNotExist(err) {
			return info, nil
		}
		return info, err
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return daemon.StatusInfo{}, nil
	}
	return info, nil
}

func readRuntimePID(pidPath string) (runtimePIDInfo, error) {
	var info runtimePIDInfo

	for attempt := 0; attempt < runtimePIDReadAttempts; attempt++ {
		data, err := os.ReadFile(pidPath)
		if err != nil {
			if os.IsNotExist(err) {
				return runtimePIDInfo{}, nil
			}
			return info, err
		}
		info.Present = true

		pidText := strings.TrimSpace(string(data))
		if pidText == "" {
			if attempt < runtimePIDReadAttempts-1 {
				time.Sleep(runtimePIDReadDelay)
				continue
			}
			return info, nil
		}

		pid, err := strconv.Atoi(pidText)
		if err != nil {
			if attempt < runtimePIDReadAttempts-1 {
				time.Sleep(runtimePIDReadDelay)
				continue
			}
			return info, nil
		}
		info.PID = pid

		live, err := processRunning(pid)
		if err != nil {
			return info, err
		}
		info.Live = live
		info.Stale = !live
		return info, nil
	}

	return info, nil
}

func processRunning(pid int) (bool, error) {
	if pid <= 0 {
		return false, nil
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false, nil
	}
	err = proc.Signal(syscall.Signal(0))
	if err == nil || errors.Is(err, syscall.EPERM) {
		return true, nil
	}
	return false, nil
}

func shouldCleanupRuntimeFiles(out statusOutput, pidInfo runtimePIDInfo, statusInfo daemon.StatusInfo) bool {
	if out.Running || out.Reachable {
		return false
	}
	if pidInfo.Stale {
		return true
	}
	if pidInfo.Present {
		return false
	}
	return out.StatusFileExists && statusInfo.PID > 0
}

func preferredDaemonURL(cfg config.Config) string {
	out, _, _, err := loadRuntimeStatus(cfg)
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

func probeDirectCLIAvailability(cfg config.Config) (bool, string) {
	const okNote = "CLI file commands use /mem/..., /mnt/..., and /sys/... paths and auto-initialize local storage without the daemon"

	slateDirExisted := pathExists(cfg.SlateDir)
	configExisted := pathExists(cfg.ConfigPath())
	dbExisted := pathExists(cfg.DBPath())

	cleanup := func() {
		if !dbExisted {
			_ = os.Remove(cfg.DBPath())
			_ = os.Remove(cfg.DBPath() + "-wal")
			_ = os.Remove(cfg.DBPath() + "-shm")
		}
		if !configExisted {
			_ = os.Remove(cfg.ConfigPath())
		}
		if !slateDirExisted {
			_ = os.Remove(cfg.SlateDir)
		}
	}

	if err := os.MkdirAll(cfg.SlateDir, 0700); err != nil {
		return false, fmt.Sprintf("direct CLI bootstrap failed: creating slate dir: %v", err)
	}
	if !configExisted {
		if err := cfg.Save(); err != nil {
			cleanup()
			return false, fmt.Sprintf("direct CLI bootstrap failed: saving config: %v", err)
		}
	}

	engine, err := state.Open(cfg.DBPath())
	if err != nil {
		cleanup()
		return false, fmt.Sprintf("direct CLI bootstrap failed: opening database: %v", err)
	}
	if err := engine.Close(); err != nil {
		cleanup()
		return false, fmt.Sprintf("direct CLI bootstrap failed: closing database: %v", err)
	}
	cleanup()
	return true, okNote
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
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
