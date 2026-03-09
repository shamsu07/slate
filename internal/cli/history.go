package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var historyLimit int
var historyJSON bool

var historyCmd = &cobra.Command{
	Use:   "history [path]",
	Short: "Show commit history for a file",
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

		if err := workspace.ValidateWorkspacePath(args[0]); err != nil {
			return fmt.Errorf("reading history for %s: %w", args[0], err)
		}

		pathState, pathStateErr := workspace.PathState(args[0])
		if pathStateErr == nil {
			emitInteractivePathWarning(cmd, pathState)
		}

		commits, err := engine.CommitLog(workspace.SessionID(), args[0], historyLimit)
		if err != nil {
			return fmt.Errorf("reading history: %w", err)
		}

		if len(commits) == 0 {
			fmt.Fprintln(cmd.OutOrStdout(), "No history found")
			return nil
		}

		if historyJSON {
			payload := map[string]any{
				"workspace": workspace.SessionID(),
				"commits":   commits,
			}
			if pathStateErr == nil {
				payload["path_state"] = pathState
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(payload)
		}

		for _, c := range commits {
			markers := historyCommitMarkers(pathStateErr, pathState, c)
			if markers != "" {
				fmt.Fprintf(cmd.OutOrStdout(), "%s %s %s %s %s\n", shortCommitID(c.ID), c.Timestamp, c.Op, c.Path, markers)
				continue
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s %s %s %s\n", shortCommitID(c.ID), c.Timestamp, c.Op, c.Path)
		}
		return nil
	},
}

func init() {
	historyCmd.Flags().IntVarP(&historyLimit, "limit", "n", 20, "max entries to show")
	historyCmd.Flags().BoolVar(&historyJSON, "json", false, "print machine-readable JSON history with full commit IDs")
}

func historyCommitMarkers(pathStateErr error, pathState state.PathState, commit state.Commit) string {
	if pathStateErr != nil {
		return ""
	}
	var markers []string
	if commit.ID == pathState.Effective.Commit.ID {
		markers = append(markers, "current")
	}
	if commit.ID == pathState.LatestVisible.Commit.ID {
		markers = append(markers, "latest-visible")
	}
	if len(markers) == 0 {
		return ""
	}
	return "[" + strings.Join(markers, ",") + "]"
}
