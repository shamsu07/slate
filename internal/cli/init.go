package cli

import (
	"fmt"
	"os"

	"github.com/shxms/slate/internal/assets"
	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Initialize slate data directory and database",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}

		if err := os.MkdirAll(cfg.SlateDir, 0700); err != nil {
			return fmt.Errorf("creating slate dir: %w", err)
		}

		engine, err := state.Open(cfg.DBPath())
		if err != nil {
			return fmt.Errorf("initializing database: %w", err)
		}
		defer engine.Close()

		// Seed /mem/CLAUDE.md if it doesn't exist
		if _, readErr := engine.Read("base", "/mem/CLAUDE.md"); readErr != nil {
			if _, err := engine.Write("base", "/mem/CLAUDE.md", assets.ClaudeMD); err != nil {
				return fmt.Errorf("seeding CLAUDE.md: %w", err)
			}
		}

		if err := cfg.Save(); err != nil {
			return fmt.Errorf("saving config: %w", err)
		}

		fmt.Fprintf(cmd.OutOrStdout(), "Initialized slate at %s\n", cfg.SlateDir)
		return nil
	},
}
