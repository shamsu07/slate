package cli

import (
	"encoding/json"
	"fmt"

	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var (
	diffFrom string
	diffTo   string
	diffJSON bool
)

var diffCmd = &cobra.Command{
	Use:   "diff <path>",
	Short: "Show a unified diff between two versions of a Slate file",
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

		result, err := workspace.Diff(args[0], diffFrom, diffTo)
		if err != nil {
			return fmt.Errorf("diffing %s: %w", args[0], err)
		}
		if diffJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
				"workspace": workspace.SessionID(),
				"result":    result,
			})
		}
		if result.PathState != nil {
			emitInteractivePathWarning(cmd, *result.PathState)
		}
		_, err = fmt.Fprint(cmd.OutOrStdout(), result.Diff)
		return err
	},
}

func init() {
	diffCmd.Flags().StringVar(&diffFrom, "from", "", "from revision (commit id, CURRENT, CURRENT~N, HEAD, HEAD~N, or EMPTY)")
	diffCmd.Flags().StringVar(&diffTo, "to", "", "to revision (commit id, CURRENT, CURRENT~N, HEAD, HEAD~N, or EMPTY)")
	diffCmd.Flags().BoolVar(&diffJSON, "json", false, "print machine-readable JSON diff metadata")
}
