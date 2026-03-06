package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/shxms/slate/internal/daemon"
	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var statusJSON bool

type statusOutput struct {
	Running bool   `json:"running"`
	PID     int    `json:"pid,omitempty"`
	URL     string `json:"url,omitempty"`
	Version string `json:"version"`

	MountPoint  string `json:"mount_point,omitempty"`
	MountStatus string `json:"mount_status,omitempty"`
	MountError  string `json:"mount_error,omitempty"`
	ReadyAt     string `json:"ready_at,omitempty"`

	SlateDir         string              `json:"slate_dir"`
	DBPath           string              `json:"db_path"`
	ConfigPath       string              `json:"config_path"`
	PIDPath          string              `json:"pid_path"`
	WebDAVPort       int                 `json:"webdav_port"`
	AllowHTTPActions bool                `json:"allow_http_actions"`
	ActionPolicy     config.ActionPolicy `json:"action_policy,omitempty"`
}

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show slate daemon status",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}

		out := statusOutput{
			Version:          config.Version,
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
				return printStatus(cmd, out)
			}
			return err
		}

		pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil {
			_ = cleanupRuntimeFiles(cfg)
			return printStatus(cmd, out)
		}

		proc, err := os.FindProcess(pid)
		if err != nil || proc.Signal(syscall.Signal(0)) != nil {
			_ = cleanupRuntimeFiles(cfg)
			return printStatus(cmd, out)
		}

		out.Running = true
		out.PID = pid

		statusData, err := os.ReadFile(daemonStatusPath(cfg.SlateDir))
		if err == nil {
			var info daemon.StatusInfo
			if json.Unmarshal(statusData, &info) == nil {
				out.URL = info.URL
				out.MountPoint = info.MountPoint
				out.MountStatus = info.MountStatus
				out.MountError = info.MountError
				out.ReadyAt = info.ReadyAt
			}
		}

		return printStatus(cmd, out)
	},
}

func init() {
	statusCmd.Flags().BoolVar(&statusJSON, "json", false, "print machine-readable JSON status")
}

func printStatus(cmd *cobra.Command, out statusOutput) error {
	if statusJSON {
		data, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), string(data))
		return err
	}

	if !out.Running {
		fmt.Fprintln(cmd.OutOrStdout(), "Slate daemon is not running")
		fmt.Fprintf(cmd.OutOrStdout(), "  Data:      %s\n", out.SlateDir)
		return nil
	}

	fmt.Fprintf(cmd.OutOrStdout(), "Slate daemon is running (PID %d)\n", out.PID)
	if out.URL != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "  URL:       %s\n", out.URL)
	}
	if out.MountPoint != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "  Mount:     %s\n", out.MountPoint)
	}
	if out.MountStatus != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "  Mounted:   %s\n", out.MountStatus)
	}
	if out.MountError != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "  MountErr:  %s\n", out.MountError)
	}
	if out.ReadyAt != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "  ReadyAt:   %s\n", out.ReadyAt)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "  Data:      %s\n", out.SlateDir)
	return nil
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
