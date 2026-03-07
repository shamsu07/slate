package cli

import (
	"encoding/json"
	"fmt"

	"github.com/shxms/slate/internal/subagent"
	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var subagentStatusJSON bool

var subagentCmd = &cobra.Command{
	Use:   "subagent",
	Short: "Inspect delegated-agent state stored in Slate",
}

var subagentStatusCmd = &cobra.Command{
	Use:   "status <path>",
	Short: "Parse a subagent status file using the shared key:value convention",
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

		data, err := workspace.Read(args[0])
		if err != nil {
			return fmt.Errorf("reading %s: %w", args[0], err)
		}
		status := subagent.Parse(args[0], data)
		if subagentStatusJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
				"workspace": workspace.SessionID(),
				"status":    status,
			})
		}
		fmt.Fprintf(cmd.OutOrStdout(), "workspace=%s path=%s parsed=%t status=%s complete=%t\n",
			workspace.SessionID(), status.Path, status.Parsed, status.Status, status.IsComplete)
		if status.Task != "" {
			fmt.Fprintf(cmd.OutOrStdout(), "task=%s\n", status.Task)
		}
		if status.Summary != "" {
			fmt.Fprintf(cmd.OutOrStdout(), "summary=%s\n", status.Summary)
		}
		if status.ResultPath != "" {
			fmt.Fprintf(cmd.OutOrStdout(), "result_path=%s\n", status.ResultPath)
		}
		return nil
	},
}

func init() {
	subagentStatusCmd.Flags().BoolVar(&subagentStatusJSON, "json", false, "print machine-readable JSON subagent status")
	subagentCmd.AddCommand(subagentStatusCmd)
}
