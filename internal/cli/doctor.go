package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

type doctorCheck struct {
	level  string
	label  string
	detail string
}

var doctorCmd = &cobra.Command{
	Use:     "doctor",
	Short:   "Diagnose local Slate readiness and next steps",
	Example: "  slate doctor\n  slate --slate-dir /tmp/slate-dev doctor\n  slate ls /mem",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}

		out, err := resolveRuntimeStatus(cfg)
		if err != nil {
			return err
		}

		_, err = fmt.Fprint(cmd.OutOrStdout(), renderDoctorReport(cfg, out))
		return err
	},
}

func renderDoctorReport(cfg config.Config, out statusOutput) string {
	var body strings.Builder
	fmt.Fprintln(&body, "Slate doctor")
	fmt.Fprintf(&body, "  Data:      %s\n", out.SlateDir)
	fmt.Fprintf(&body, "  Config:    %s\n", out.ConfigPath)
	fmt.Fprintf(&body, "  DB:        %s\n", out.DBPath)
	if out.URL != "" {
		fmt.Fprintf(&body, "  URL:       %s\n", out.URL)
	}
	if out.MountPoint != "" {
		fmt.Fprintf(&body, "  Mount:     %s\n", out.MountPoint)
	}

	body.WriteString("\nChecks:\n")
	for _, check := range doctorChecks(out) {
		fmt.Fprintf(&body, "  %-4s %-10s %s\n", check.level, check.label, check.detail)
	}

	body.WriteString("\nNext:\n")
	for _, step := range doctorNextSteps(cfg, out) {
		fmt.Fprintf(&body, "  - %s\n", step)
	}
	return body.String()
}

func doctorChecks(out statusOutput) []doctorCheck {
	checks := []doctorCheck{
		doctorCLICommandCheck(),
		doctorDirectCLICommandCheck(out),
		doctorDaemonCheck(out),
		doctorReadinessCheck(out),
		doctorAPICheck(out),
		doctorMountCheck(out),
		doctorStorageCheck(out),
	}
	return checks
}

func doctorCLICommandCheck() doctorCheck {
	if path, ok := slateOnPath(); ok {
		return doctorCheck{
			level:  "OK",
			label:  "cli",
			detail: fmt.Sprintf("slate found on PATH at %s", path),
		}
	}
	if path := currentSlateBinaryPath(); path != "" {
		return doctorCheck{
			level:  "WARN",
			label:  "cli",
			detail: fmt.Sprintf("slate is not on PATH; use %q directly or install it", path),
		}
	}
	return doctorCheck{
		level:  "WARN",
		label:  "cli",
		detail: "slate is not on PATH; use ./bin/slate directly or install it",
	}
}

func doctorDirectCLICommandCheck(out statusOutput) doctorCheck {
	if out.DirectCLIAvailable {
		return doctorCheck{
			level:  "OK",
			label:  "direct",
			detail: emptyIfBlank(out.DirectCLINote, "CLI file commands work with /mem/..., /mnt/..., and /sys/... paths even when the daemon is stopped"),
		}
	}
	return doctorCheck{
		level:  "FAIL",
		label:  "direct",
		detail: emptyIfBlank(out.DirectCLINote, "direct CLI access is unavailable"),
	}
}

func doctorDaemonCheck(out statusOutput) doctorCheck {
	if out.Running {
		return doctorCheck{
			level:  "OK",
			label:  "daemon",
			detail: fmt.Sprintf("running with PID %d", out.PID),
		}
	}
	return doctorCheck{
		level:  "WARN",
		label:  "daemon",
		detail: "not running",
	}
}

func doctorReadinessCheck(out statusOutput) doctorCheck {
	switch {
	case out.StatusFileExists:
		detail := "status file present"
		if out.ReadyAt != "" {
			detail = fmt.Sprintf("status file present (ready_at %s)", out.ReadyAt)
		}
		return doctorCheck{
			level:  "OK",
			label:  "ready",
			detail: detail,
		}
	case out.Running:
		return doctorCheck{
			level:  "WARN",
			label:  "ready",
			detail: "daemon process exists but status.json is missing",
		}
	default:
		return doctorCheck{
			level:  "INFO",
			label:  "ready",
			detail: "status.json is not present",
		}
	}
}

func doctorAPICheck(out statusOutput) doctorCheck {
	switch {
	case out.Reachable:
		return doctorCheck{
			level:  "OK",
			label:  "api",
			detail: fmt.Sprintf("reachable at %s", out.URL),
		}
	case out.Running && out.HealthError != "":
		return doctorCheck{
			level:  "FAIL",
			label:  "api",
			detail: fmt.Sprintf("daemon is running but health probe failed: %s", out.HealthError),
		}
	case out.Running:
		return doctorCheck{
			level:  "FAIL",
			label:  "api",
			detail: "daemon is running but API reachability is unknown",
		}
	default:
		detail := "start the daemon to enable HTTP API and optional WebDAV access"
		if out.DirectCLIAvailable {
			detail += "; direct CLI file commands work without it"
		}
		return doctorCheck{
			level:  "INFO",
			label:  "api",
			detail: detail,
		}
	}
}

func doctorMountCheck(out statusOutput) doctorCheck {
	switch out.MountStatus {
	case "mounted":
		return doctorCheck{
			level:  "OK",
			label:  "mount",
			detail: fmt.Sprintf("mounted at %s", out.MountPoint),
		}
	case "disabled":
		return doctorCheck{
			level:  "INFO",
			label:  "mount",
			detail: "disabled by runtime configuration",
		}
	case "external":
		return doctorCheck{
			level:  "INFO",
			label:  "mount",
			detail: "OS-managed WebDAV mount flow started, but Slate did not verify a local mount path",
		}
	case "failed":
		if out.MountRequired {
			return doctorCheck{
				level:  "FAIL",
				label:  "mount",
				detail: fmt.Sprintf("mount failed and is required: %s", emptyIfBlank(out.MountError, "unknown error")),
			}
		}
		return doctorCheck{
			level:  "WARN",
			label:  "mount",
			detail: fmt.Sprintf("mount failed but is optional: %s", emptyIfBlank(out.MountError, "unknown error")),
		}
	case "":
		if out.Running {
			return doctorCheck{
				level:  "WARN",
				label:  "mount",
				detail: "daemon is running but mount state is not recorded",
			}
		}
		return doctorCheck{
			level:  "INFO",
			label:  "mount",
			detail: "not active because the daemon is not running",
		}
	default:
		return doctorCheck{
			level:  "WARN",
			label:  "mount",
			detail: fmt.Sprintf("unexpected mount status %q", out.MountStatus),
		}
	}
}

func doctorStorageCheck(out statusOutput) doctorCheck {
	configExists := fileExists(out.ConfigPath)
	dbExists := fileExists(out.DBPath)

	switch {
	case configExists && dbExists:
		return doctorCheck{
			level:  "OK",
			label:  "storage",
			detail: "config and database are present",
		}
	case configExists:
		return doctorCheck{
			level:  "WARN",
			label:  "storage",
			detail: "config exists but database is missing",
		}
	case dbExists:
		return doctorCheck{
			level:  "WARN",
			label:  "storage",
			detail: "database exists but config.json is missing",
		}
	default:
		if !out.DirectCLIAvailable {
			return doctorCheck{
				level:  "WARN",
				label:  "storage",
				detail: "config and database are not initialized, and direct CLI bootstrap is currently unavailable",
			}
		}
		return doctorCheck{
			level:  "INFO",
			label:  "storage",
			detail: "config and database have not been initialized yet; direct CLI file commands will create them on first use",
		}
	}
}

func doctorNextSteps(cfg config.Config, out statusOutput) []string {
	var steps []string
	if _, ok := slateOnPath(); !ok {
		steps = append(steps, fmt.Sprintf("If `slate` is not on PATH, use %s directly or install it with `make install PREFIX=$HOME/.local`", directSlateInvocationHint()))
	}
	switch {
	case !out.Running:
		if out.DirectCLIAvailable {
			steps = append(steps, fmt.Sprintf("Direct CLI file commands auto-initialize local state: %s ls /mem", slateCommand(cfg.SlateDir, "")))
		} else {
			steps = append(steps, fmt.Sprintf("Direct CLI access is unavailable: %s", out.DirectCLINote))
		}
		steps = append(steps, fmt.Sprintf("Start the daemon only if you need the HTTP API or optional WebDAV mount: %s daemon", slateCommand(cfg.SlateDir, "")))
		if !fileExists(out.ConfigPath) || !fileExists(out.DBPath) {
			steps = append(steps, fmt.Sprintf("If you want to bootstrap storage explicitly instead, run: %s init", slateCommand(cfg.SlateDir, "")))
		}
		if out.DirectCLIAvailable {
			steps = append(steps, "Use /mem/... for local context, /mnt/<name>/... for mounted APIs, and /sys/mounts/<name>/... for mount state even when the daemon is stopped")
		}
	case out.Running && !out.Reachable:
		steps = append(steps, fmt.Sprintf("The daemon process exists but the API is not responding at %s", out.HealthPath))
		if out.DirectCLIAvailable {
			steps = append(steps, fmt.Sprintf("Direct CLI file commands still work: %s ls /mem", slateCommand(cfg.SlateDir, "")))
		} else {
			steps = append(steps, fmt.Sprintf("Direct CLI access is unavailable: %s", out.DirectCLINote))
		}
		steps = append(steps, fmt.Sprintf("Inspect logs or restart cleanly: %s stop", slateCommand(cfg.SlateDir, "")))
	case out.MountStatus == "disabled":
		if out.DirectCLIAvailable {
			steps = append(steps, "Mount mode is off; use direct CLI or API access by default")
		} else {
			steps = append(steps, "Mount mode is off; use API access by default until direct CLI bootstrap is fixed")
		}
		steps = append(steps, fmt.Sprintf("If you want a mounted workspace, restart with: %s daemon --mount", slateCommand(cfg.SlateDir, "")))
		if out.DirectCLIAvailable {
			steps = append(steps, fmt.Sprintf("Mountless fallback works through: %s ls /mem", slateCommand(cfg.SlateDir, "")))
		}
	case out.MountStatus == "external":
		steps = append(steps, "The OS accepted the WebDAV mount flow, but Slate did not verify the final mount location")
		if out.DirectCLIAvailable {
			steps = append(steps, fmt.Sprintf("Mountless fallback still works through: %s ls /mem", slateCommand(cfg.SlateDir, "")))
		}
	case out.MountStatus == "failed" && !out.MountRequired:
		if out.DirectCLIAvailable {
			steps = append(steps, "Mount failure is non-fatal; continue with direct CLI or API access")
			steps = append(steps, fmt.Sprintf("Try: %s ls /mem", slateCommand(cfg.SlateDir, "")))
		} else {
			steps = append(steps, "Mount failure is non-fatal; continue with API access while direct CLI bootstrap is unavailable")
		}
		steps = append(steps, "If you need the mount, restart the daemon and follow the manual mount hint printed on startup")
	default:
		steps = append(steps, "Slate is ready; use the mounted path if you want shell-native files")
		if out.DirectCLIAvailable {
			steps = append(steps, fmt.Sprintf("Mountless fallback always works through: %s ls /mem", slateCommand(cfg.SlateDir, "")))
		}
	}
	return steps
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func emptyIfBlank(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
