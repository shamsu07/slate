package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var statusJSON bool

type statusOutput struct {
	Running            bool   `json:"running"`
	Reachable          bool   `json:"reachable"`
	DirectCLIAvailable bool   `json:"direct_cli_available"`
	DirectCLINote      string `json:"direct_cli_note,omitempty"`
	PID                int    `json:"pid,omitempty"`
	URL                string `json:"url,omitempty"`
	Version            string `json:"version"`
	MountRequired      bool   `json:"mount_required"`

	MountPoint  string `json:"mount_point,omitempty"`
	MountStatus string `json:"mount_status,omitempty"`
	MountError  string `json:"mount_error,omitempty"`
	ReadyAt     string `json:"ready_at,omitempty"`
	HealthPath  string `json:"health_path,omitempty"`
	HealthState string `json:"health_state,omitempty"`
	HealthError string `json:"health_error,omitempty"`

	SlateDir         string              `json:"slate_dir"`
	DBPath           string              `json:"db_path"`
	ConfigPath       string              `json:"config_path"`
	PIDPath          string              `json:"pid_path"`
	PIDFilePresent   bool                `json:"pid_file_present"`
	StatusFileExists bool                `json:"status_file_present"`
	WebDAVPort       int                 `json:"webdav_port"`
	AllowExecActions bool                `json:"allow_exec_actions"`
	AllowHTTPActions bool                `json:"allow_http_actions"`
	ActionPolicy     config.ActionPolicy `json:"action_policy,omitempty"`
}

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show Slate daemon status",
	Long: strings.TrimSpace(`
Show whether the daemon process exists, whether status.json is present, and whether
the local HTTP API is reachable.

Direct CLI file commands use /mem/..., /mnt/..., and /sys/... paths without the daemon. Start the daemon only
when you need the HTTP API or the optional WebDAV mount. In --json output,
direct_cli_available=true means mountless CLI file access is still usable even if
running=false and reachable=false.
`),
	Example: strings.Join([]string{
		"  slate status --json",
		"  slate --slate-dir /tmp/slate-dev status",
		"  slate ls /mem",
	}, "\n"),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		out, err := resolveRuntimeStatus(cfg)
		if err != nil {
			return err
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
		if out.DirectCLIAvailable {
			fmt.Fprintln(cmd.OutOrStdout(), "  Direct:    CLI file commands still work and auto-initialize local storage")
		} else {
			fmt.Fprintf(cmd.OutOrStdout(), "  Direct:    unavailable (%s)\n", out.DirectCLINote)
		}
		return nil
	}

	if out.PID > 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "Slate daemon is running (PID %d)\n", out.PID)
	} else {
		fmt.Fprintln(cmd.OutOrStdout(), "Slate daemon is running")
	}
	if out.URL != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "  URL:       %s\n", out.URL)
	}
	if out.MountPoint != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "  Mount:     %s\n", out.MountPoint)
	}
	if out.MountStatus != "" {
		if out.MountRequired {
			fmt.Fprintf(cmd.OutOrStdout(), "  Mounted:   %s\n", out.MountStatus)
		} else {
			fmt.Fprintf(cmd.OutOrStdout(), "  Mounted:   %s (optional)\n", out.MountStatus)
		}
	}
	if out.MountError != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "  MountErr:  %s\n", out.MountError)
	}
	if out.ReadyAt != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "  ReadyAt:   %s\n", out.ReadyAt)
	}
	if out.HealthPath != "" {
		if out.Reachable {
			fmt.Fprintf(cmd.OutOrStdout(), "  API:       reachable (%s)\n", out.HealthState)
		} else if out.HealthError != "" {
			fmt.Fprintf(cmd.OutOrStdout(), "  API:       unreachable (%s)\n", out.HealthError)
			if out.DirectCLIAvailable {
				fmt.Fprintln(cmd.OutOrStdout(), "  Direct:    CLI file commands still work with /mem/..., /mnt/..., and /sys/... paths")
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "  Direct:    unavailable (%s)\n", out.DirectCLINote)
			}
		} else {
			fmt.Fprintf(cmd.OutOrStdout(), "  API:       unreachable\n")
			if out.DirectCLIAvailable {
				fmt.Fprintln(cmd.OutOrStdout(), "  Direct:    CLI file commands still work with /mem/..., /mnt/..., and /sys/... paths")
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "  Direct:    unavailable (%s)\n", out.DirectCLINote)
			}
		}
	}
	fmt.Fprintf(cmd.OutOrStdout(), "  Data:      %s\n", out.SlateDir)
	return nil
}
