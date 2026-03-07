package cli

import (
	"fmt"
	"strings"

	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Initialize Slate storage explicitly",
	Long: strings.TrimSpace(`
Create the Slate data directory, config file, database, and seeded /mem/CLAUDE.md.

Direct CLI file commands such as ls, read, write, search, watch, and subagent also
auto-initialize this local storage on first use, so running init is optional.
`),
	Example: strings.Join([]string{
		"  slate init",
		"  slate --slate-dir /tmp/slate-dev init",
	}, "\n"),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}

		engine, err := openBootstrappedEngine(cfg)
		if err != nil {
			return err
		}
		defer engine.Close()

		fmt.Fprintf(cmd.OutOrStdout(), "Initialized slate at %s\n", cfg.SlateDir)
		return nil
	},
}
