package cli

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var stopCmd = &cobra.Command{
	Use:   "stop",
	Short: "Stop the running slate daemon",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}

		data, err := os.ReadFile(cfg.PIDPath())
		if err != nil {
			if os.IsNotExist(err) {
				fmt.Fprintln(cmd.OutOrStdout(), "Slate daemon is not running")
				return nil
			}
			return err
		}

		pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil {
			fmt.Fprintln(cmd.OutOrStdout(), "Invalid PID file, cleaning up")
			os.Remove(cfg.PIDPath())
			return nil
		}

		proc, err := os.FindProcess(pid)
		if err != nil || proc.Signal(syscall.Signal(0)) != nil {
			fmt.Fprintln(cmd.OutOrStdout(), "Slate daemon is not running (stale PID file)")
			os.Remove(cfg.PIDPath())
			return nil
		}

		// Send SIGTERM
		if err := proc.Signal(syscall.SIGTERM); err != nil {
			return fmt.Errorf("sending signal: %w", err)
		}

		// Wait for process to stop
		for i := 0; i < 30; i++ {
			time.Sleep(100 * time.Millisecond)
			if proc.Signal(syscall.Signal(0)) != nil {
				fmt.Fprintf(cmd.OutOrStdout(), "Slate daemon stopped (PID %d)\n", pid)
				// Clean up PID file if still present
				_ = os.Remove(cfg.PIDPath())
				return nil
			}
		}

		if err := proc.Signal(syscall.SIGKILL); err != nil {
			return fmt.Errorf("daemon (PID %d) did not stop within 3s and SIGKILL failed: %w", pid, err)
		}

		for i := 0; i < 20; i++ {
			time.Sleep(100 * time.Millisecond)
			if proc.Signal(syscall.Signal(0)) != nil {
				fmt.Fprintf(cmd.OutOrStdout(), "Slate daemon killed (PID %d)\n", pid)
				_ = os.Remove(cfg.PIDPath())
				return nil
			}
		}

		return fmt.Errorf("daemon (PID %d) did not stop after SIGTERM and SIGKILL", pid)
	},
}
