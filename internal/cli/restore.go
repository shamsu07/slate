package cli

import (
	"fmt"

	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var (
	restoreCommit string
	restoreHead   int
)

var restoreCmd = &cobra.Command{
	Use:   "restore <path>",
	Short: "Restore a file from an earlier version",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if (restoreCommit == "" && restoreHead <= 0) || (restoreCommit != "" && restoreHead > 0) {
			return fmt.Errorf("provide exactly one of --commit or --head")
		}

		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		engine, workspace, err := openWorkspace(cfg)
		if err != nil {
			return err
		}
		defer engine.Close()

		path := args[0]
		if err := workspace.ValidateWorkspacePath(path); err != nil {
			return fmt.Errorf("restoring %s: %w", path, err)
		}
		sourceCommit, err := resolveRestoreCommit(engine, path, restoreCommit, restoreHead)
		if err != nil {
			return fmt.Errorf("resolving restore source: %w", err)
		}

		restoredCommit, bytes, err := engine.Restore("base", path, sourceCommit)
		if err != nil {
			return fmt.Errorf("restoring %s: %w", path, err)
		}

		fmt.Fprintf(cmd.OutOrStdout(), "Restored %s from %s as %s (%d bytes)\n", path, sourceCommit, restoredCommit, bytes)
		return nil
	},
}

func init() {
	restoreCmd.Flags().StringVar(&restoreCommit, "commit", "", "restore from a specific commit ID")
	restoreCmd.Flags().IntVar(&restoreHead, "head", 0, "restore from HEAD~N")
}

func resolveRestoreCommit(engine *state.Engine, path, commit string, head int) (state.CommitID, error) {
	if commit != "" {
		return state.CommitID(commit), nil
	}
	if head <= 0 {
		return "", fmt.Errorf("missing restore source")
	}
	return engine.HeadMinusNForPath("base", path, head)
}
