package cli

import (
	"encoding/json"
	"fmt"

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

		commits, err := engine.CommitLog(workspace.SessionID(), args[0], historyLimit)
		if err != nil {
			return fmt.Errorf("reading history: %w", err)
		}

		if len(commits) == 0 {
			fmt.Fprintln(cmd.OutOrStdout(), "No history found")
			return nil
		}

		if historyJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
				"workspace": workspace.SessionID(),
				"commits":   commits,
			})
		}

		for _, c := range commits {
			fmt.Fprintf(cmd.OutOrStdout(), "%s %s %s %s\n", c.ID[:12], c.Timestamp, c.Op, c.Path)
		}
		return nil
	},
}

func init() {
	historyCmd.Flags().IntVarP(&historyLimit, "limit", "n", 20, "max entries to show")
	historyCmd.Flags().BoolVar(&historyJSON, "json", false, "print machine-readable JSON history with full commit IDs")
}
