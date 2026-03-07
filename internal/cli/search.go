package cli

import (
	"encoding/json"
	"fmt"

	"github.com/shxms/slate/internal/vfs"
	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var (
	searchLimit = 50
	searchJSON  bool
)

var searchCmd = &cobra.Command{
	Use:     "search <query> [path]",
	Aliases: []string{"grep"},
	Short:   "Search current Slate files without requiring a mount",
	Args:    cobra.RangeArgs(1, 2),
	RunE: func(cmd *cobra.Command, args []string) error {
		path := "/mem"
		if len(args) == 2 {
			path = args[1]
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

		matches, err := workspace.Search(path, args[0], searchLimit)
		if err != nil {
			return fmt.Errorf("searching %s: %w", path, err)
		}

		if searchJSON {
			return writeSearchJSON(cmd, path, args[0], matches)
		}
		for _, match := range matches {
			fmt.Fprintf(cmd.OutOrStdout(), "%s:%d:%s\n", match.Path, match.Line, match.Text)
		}
		return nil
	},
}

func init() {
	searchCmd.Flags().IntVar(&searchLimit, "limit", 50, "maximum number of matches to return")
	searchCmd.Flags().BoolVar(&searchJSON, "json", false, "print machine-readable JSON search results")
}

func writeSearchJSON(cmd *cobra.Command, path, query string, matches []vfs.SearchMatch) error {
	payload := map[string]any{
		"path":    path,
		"query":   query,
		"matches": matches,
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), string(data))
	return err
}
