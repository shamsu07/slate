package cli

import (
	"strings"

	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var cfgSlateDir string
var cfgWorkspace string

var rootCmd = &cobra.Command{
	Use:   "slate",
	Short: "Local context runtime for coding agents",
	Long: strings.TrimSpace(`
Slate provides a local, versioned workspace where agents use /mem/... paths through
direct CLI file commands, the local HTTP API, or the optional WebDAV mount.

Use the CLI first.
Direct CLI file commands auto-initialize local storage on first use.
Start the daemon only when you need the HTTP API or the optional mount.
`),
	Example: strings.Join([]string{
		"  slate ls /mem",
		"  slate stat /mem/plan.md",
		"  slate http https://example.com --json",
		"  slate write /mem/plan.md 'next step'",
		"  slate daemon",
		"  slate --workspace worker-1 ls /mem",
	}, "\n"),
}

func init() {
	rootCmd.PersistentFlags().StringVar(&cfgSlateDir, "slate-dir", "", "slate data directory (default: ~/.slate)")
	rootCmd.PersistentFlags().StringVar(&cfgWorkspace, "workspace", state.BaseWorkspaceID, "workspace name for context and history operations")
	rootCmd.AddCommand(initCmd)
	rootCmd.AddCommand(bootstrapCmd)
	rootCmd.AddCommand(daemonCmd)
	rootCmd.AddCommand(statusCmd)
	rootCmd.AddCommand(doctorCmd)
	rootCmd.AddCommand(historyCmd)
	rootCmd.AddCommand(restoreCmd)
	rootCmd.AddCommand(diffCmd)
	rootCmd.AddCommand(watchCmd)
	rootCmd.AddCommand(lsCmd)
	rootCmd.AddCommand(searchCmd)
	rootCmd.AddCommand(statCmd)
	rootCmd.AddCommand(httpCmd)
	rootCmd.AddCommand(readCmd)
	rootCmd.AddCommand(writeCmd)
	rootCmd.AddCommand(rmCmd)
	rootCmd.AddCommand(subagentCmd)
	rootCmd.AddCommand(stopCmd)
	rootCmd.Version = config.Version
}

func Execute() error {
	return rootCmd.Execute()
}
