package cli

import (
	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var cfgSlateDir string

var rootCmd = &cobra.Command{
	Use:   "slate",
	Short: "Agentic filesystem — virtual filesystem for AI agents",
	Long:  "Slate provides a local, versioned workspace where AI agents interact through normal file paths, direct CLI file commands, or a small local API.",
}

func init() {
	rootCmd.PersistentFlags().StringVar(&cfgSlateDir, "slate-dir", "", "slate data directory (default: ~/.slate)")
	rootCmd.AddCommand(initCmd)
	rootCmd.AddCommand(bootstrapCmd)
	rootCmd.AddCommand(daemonCmd)
	rootCmd.AddCommand(statusCmd)
	rootCmd.AddCommand(historyCmd)
	rootCmd.AddCommand(restoreCmd)
	rootCmd.AddCommand(lsCmd)
	rootCmd.AddCommand(searchCmd)
	rootCmd.AddCommand(readCmd)
	rootCmd.AddCommand(writeCmd)
	rootCmd.AddCommand(rmCmd)
	rootCmd.AddCommand(stopCmd)
	rootCmd.Version = config.Version
}

func Execute() error {
	return rootCmd.Execute()
}
