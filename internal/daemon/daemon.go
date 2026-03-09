package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/shxms/slate/internal/assets"
	"github.com/shxms/slate/internal/fileutil"
	"github.com/shxms/slate/internal/mount"
	"github.com/shxms/slate/internal/provider"
	"github.com/shxms/slate/internal/provider/memory"
	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/internal/transport/webdav"
	"github.com/shxms/slate/internal/vfs"
	"github.com/shxms/slate/pkg/config"
)

type Options struct {
	Config config.Config
	Port   int // override WebDAV port (0 = use config)
}

// StatusInfo is written to status.json while the daemon is running.
type StatusInfo struct {
	PID           int    `json:"pid"`
	URL           string `json:"url,omitempty"`
	MountPoint    string `json:"mount_point,omitempty"`
	MountStatus   string `json:"mount_status,omitempty"`
	MountRequired bool   `json:"mount_required"`
	MountError    string `json:"mount_error,omitempty"`
	ReadyAt       string `json:"ready_at,omitempty"`
}

const baseSessionID = "base"

var (
	mountWebDAV   = mount.Mount
	unmountWebDAV = mount.Unmount
)

func Run(opts Options) error {
	logger := slog.Default()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	go func() {
		<-sigCh
		logger.Info("daemon shutdown signal received")
		fmt.Println("\nShutting down...")
		cancel()
	}()

	return run(ctx, opts)
}

func run(ctx context.Context, opts Options) error {
	cfg := opts.Config

	// Auto-init: ensure slate dir exists
	if err := os.MkdirAll(cfg.SlateDir, 0700); err != nil {
		return fmt.Errorf("creating slate dir: %w", err)
	}
	if cfg.MountEnabled {
		if strings.TrimSpace(cfg.MountPoint) == "" {
			return fmt.Errorf("creating mount point: mount_enabled is true but mount_point is empty")
		}
		if err := os.MkdirAll(cfg.MountPoint, 0755); err != nil {
			return fmt.Errorf("creating mount point: %w", err)
		}
	}
	if err := ensureConfigFile(cfg); err != nil {
		return fmt.Errorf("ensuring config file: %w", err)
	}

	// Clean stale PID file
	if err := cleanStalePID(cfg.PIDPath()); err != nil {
		return err
	}

	if err := checkSingleInstance(cfg.PIDPath()); err != nil {
		return err
	}

	engine, err := state.Open(cfg.DBPath())
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	defer engine.Close()

	// Seed CLAUDE.md if it doesn't exist
	if err := seedClaudeMD(engine); err != nil {
		return fmt.Errorf("seeding CLAUDE.md: %w", err)
	}

	memProvider := memory.New(engine)
	providers := map[string]provider.Provider{
		memProvider.Prefix(): memProvider,
	}

	v := vfs.New(engine, baseSessionID, providers)

	if err := writePID(cfg.PIDPath()); err != nil {
		return fmt.Errorf("writing PID file: %w", err)
	}
	pidPath := cfg.PIDPath()
	statusFilePath := statusPath(cfg.SlateDir)
	cleanupFiles := true
	defer func() {
		if cleanupFiles {
			_ = os.Remove(pidPath)
			_ = os.Remove(statusFilePath)
		}
	}()

	port := cfg.WebDAVPort
	if opts.Port > 0 {
		port = opts.Port
	}

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	t := webdav.New(v, engine, cfg, addr)
	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- t.Serve(ctx)
	}()

	logger := slog.Default()
	logger.Info("daemon starting", "slate_dir", cfg.SlateDir, "mount_enabled", cfg.MountEnabled, "mount_point", cfg.MountPoint, "port", port)
	fmt.Println("Slate daemon starting")
	var statusInfo StatusInfo
	var mountedByDaemon bool
	select {
	case err = <-serveErrCh:
		return err
	case listenAddr := <-t.Ready():
		url := fmt.Sprintf("http://%s", listenAddr)
		statusInfo = StatusInfo{
			PID:           os.Getpid(),
			URL:           url,
			MountRequired: false,
			ReadyAt:       time.Now().UTC().Format(time.RFC3339Nano),
		}

		logger.Info("daemon ready", "url", url, "mount_enabled", cfg.MountEnabled, "mount_point", cfg.MountPoint)
		fmt.Printf("API ready at %s\n", url)
		if cfg.MountEnabled {
			fmt.Printf("Configured workspace mount point: %s\n", cfg.MountPoint)
			mountResult, mountErr := mountWebDAV(url, cfg.MountPoint)
			if mountErr != nil {
				statusInfo.MountStatus = "failed"
				statusInfo.MountError = mountErr.Error()
				logger.Warn("workspace mount failed", "mount_point", cfg.MountPoint, "url", url, "error", mountErr)
				fmt.Printf("Mount status: failed (%v)\n", mountErr)
				fmt.Println("Slate is still usable through the local API and direct CLI file commands.")
			} else {
				statusInfo.MountStatus = mountResult.Status
				statusInfo.MountPoint = mountResult.MountPoint
				mountedByDaemon = mountResult.CanUnmount && mountResult.Status == mount.StatusMounted
				switch mountResult.Status {
				case mount.StatusMounted:
					logger.Info("workspace mounted", "mount_point", mountResult.MountPoint, "url", url)
					fmt.Printf("Mount status: mounted at %s\n", mountResult.MountPoint)
				case mount.StatusExternal:
					logger.Info("workspace mount delegated to OS", "configured_mount_point", cfg.MountPoint, "url", url)
					fmt.Println("Mount status: external")
					if mountResult.Message != "" {
						fmt.Println(mountResult.Message)
					}
					fmt.Println("Slate is still usable through the local API and direct CLI file commands.")
				default:
					logger.Info("workspace mount completed with custom status", "status", mountResult.Status, "mount_point", mountResult.MountPoint, "url", url)
					fmt.Printf("Mount status: %s\n", mountResult.Status)
				}
			}
		} else {
			statusInfo.MountStatus = "disabled"
			logger.Info("mount mode disabled", "url", url)
			fmt.Println("Mount status: disabled")
			fmt.Println("Slate is ready through the local API and direct CLI file commands.")
		}
		if err := writeStatus(cfg.SlateDir, statusInfo); err != nil {
			logger.Error("status write failed", "path", statusFilePath, "error", err)
			fmt.Printf("Failed to write status file: %v\n", err)
		}
		fmt.Println(readyLine(statusInfo))
	}

	err = <-serveErrCh
	if cfg.MountEnabled && statusInfo.URL != "" && mountedByDaemon {
		if unmountErr := unmountWebDAV(statusInfo.URL, statusInfo.MountPoint); err == nil && unmountErr != nil {
			err = unmountErr
		}
	}
	if removeErr := os.Remove(pidPath); err == nil && removeErr != nil && !os.IsNotExist(removeErr) {
		err = removeErr
	}
	if removeErr := os.Remove(statusFilePath); err == nil && removeErr != nil && !os.IsNotExist(removeErr) {
		err = removeErr
	}
	cleanupFiles = false

	if err != nil {
		logger.Error("daemon stopped with error", "error", err)
	} else {
		logger.Info("daemon stopped cleanly")
	}
	fmt.Println("Slate daemon stopped")
	return err
}

func cleanStalePID(pidPath string) error {
	data, err := os.ReadFile(pidPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		// Invalid PID file, remove it
		os.Remove(pidPath)
		return nil
	}

	proc, err := os.FindProcess(pid)
	if err != nil {
		os.Remove(pidPath)
		return nil
	}
	if proc.Signal(syscall.Signal(0)) != nil {
		// Process not running, clean up stale PID
		os.Remove(pidPath)
	}
	return nil
}

func checkSingleInstance(pidPath string) error {
	data, err := os.ReadFile(pidPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return nil
	}

	proc, err := os.FindProcess(pid)
	if err != nil {
		return nil
	}
	if proc.Signal(syscall.Signal(0)) == nil {
		return fmt.Errorf("slate daemon already running (PID %d)", pid)
	}
	return nil
}

func writePID(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.WriteString(strconv.Itoa(os.Getpid())); err != nil {
		return err
	}
	return f.Sync()
}

func ensureConfigFile(cfg config.Config) error {
	if _, err := os.Stat(cfg.ConfigPath()); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	return cfg.Save()
}

func seedClaudeMD(engine *state.Engine) error {
	// Only seed if /mem/CLAUDE.md doesn't already exist
	if _, err := engine.Read("base", "/mem/CLAUDE.md"); err == nil {
		return nil
	} else if !errors.Is(err, state.ErrNotFound) {
		return err
	}
	_, err := engine.Write("base", "/mem/CLAUDE.md", assets.ClaudeMD)
	return err
}

func statusPath(slateDir string) string {
	return filepath.Join(slateDir, "status.json")
}

func writeStatus(slateDir string, info StatusInfo) error {
	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WritePrivateFile(statusPath(slateDir), data)
}

func readyLine(info StatusInfo) string {
	parts := []string{
		fmt.Sprintf("READY url=%s", info.URL),
	}
	if strings.TrimSpace(info.MountPoint) != "" {
		parts = append(parts, fmt.Sprintf("mount_point=%s", info.MountPoint))
	}
	parts = append(parts,
		fmt.Sprintf("mount_status=%s", info.MountStatus),
		fmt.Sprintf("mount_required=%t", info.MountRequired),
	)
	return strings.Join(parts, " ")
}
