package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var (
	watchTimeoutMS int
	watchSince     string
	watchJSON      bool
)

var watchCmd = &cobra.Command{
	Use:   "watch <path>",
	Short: "Wait for one file to change",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		engine, workspace, err := openWorkspace(cfg)
		if err != nil {
			return err
		}
		defer engine.Close()

		timeout := time.Duration(watchTimeoutMS) * time.Millisecond
		snapshot, timedOut, err := workspace.WaitForChange(context.Background(), args[0], watchSince, timeout)
		if err != nil {
			return fmt.Errorf("watching %s: %w", args[0], err)
		}
		if watchJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
				"workspace":  workspace.SessionID(),
				"path":       args[0],
				"timed_out":  timedOut,
				"changed":    !timedOut,
				"since":      watchSince,
				"snapshot":   snapshot,
				"timeout_ms": watchTimeoutMS,
			})
		}
		fmt.Fprintf(cmd.OutOrStdout(), "workspace=%s path=%s changed=%t timed_out=%t exists=%t commit=%s\n",
			workspace.SessionID(), snapshot.Path, !timedOut, timedOut, snapshot.Exists, snapshot.CommitID)
		return nil
	},
}

func init() {
	watchCmd.Flags().IntVar(&watchTimeoutMS, "timeout-ms", 30000, "maximum time to wait; 0 waits indefinitely")
	watchCmd.Flags().StringVar(&watchSince, "since-commit", "", "treat this commit id as the last-seen version")
	watchCmd.Flags().BoolVar(&watchJSON, "json", false, "print machine-readable JSON watch results")
}
