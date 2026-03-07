package cli

import (
	"fmt"
	"strconv"

	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var (
	restoreCommit string
	restoreHead   string
)

var restoreCmd = &cobra.Command{
	Use:   "restore <path>",
	Short: "Restore a file from an earlier version",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		headValue, headProvided, err := parseRestoreHead(restoreHead)
		if err != nil {
			return err
		}
		if (restoreCommit == "" && !headProvided) || (restoreCommit != "" && headProvided) {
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
		sourceCommit, err := resolveRestoreCommit(engine, workspace.SessionID(), path, restoreCommit, headValue)
		if err != nil {
			return fmt.Errorf("resolving restore source: %w", err)
		}

		restoredCommit, bytes, err := engine.Restore(workspace.SessionID(), path, sourceCommit)
		if err != nil {
			return fmt.Errorf("restoring %s: %w", path, err)
		}

		fmt.Fprintf(cmd.OutOrStdout(), "Restored %s from %s as %s (%d bytes)\n", path, sourceCommit, restoredCommit, bytes)
		return nil
	},
}

func init() {
	restoreCmd.Flags().StringVar(&restoreCommit, "commit", "", "restore from a specific commit ID")
	restoreCmd.Flags().StringVar(&restoreHead, "head", "", "restore from HEAD~N (0 means current HEAD)")
}

func resolveRestoreCommit(engine *state.Engine, workspaceID, path, commit string, head int) (state.CommitID, error) {
	if commit != "" {
		return state.CommitID(commit), nil
	}
	if head < 0 {
		return "", fmt.Errorf("missing restore source")
	}
	return engine.HeadMinusNForPath(workspaceID, path, head)
}

func parseRestoreHead(raw string) (int, bool, error) {
	if raw == "" {
		return 0, false, nil
	}
	head, err := strconv.Atoi(raw)
	if err != nil {
		return 0, false, fmt.Errorf("invalid --head value %q", raw)
	}
	if head < 0 {
		return 0, false, fmt.Errorf("--head must be >= 0")
	}
	return head, true, nil
}
