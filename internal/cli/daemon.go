package cli

import (
	"fmt"

	"github.com/shxms/slate/internal/daemon"
	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var (
	daemonPort  int
	daemonMount bool
)

var daemonCmd = &cobra.Command{
	Use:     "daemon",
	Aliases: []string{"start"},
	Short:   "Start the Slate daemon in the foreground",
	Long:    "Starts the local Slate runtime, prints a READY line once the API is usable, and optionally enables WebDAV mount mode.",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		if daemonMount {
			cfg.MountEnabled = true
		}

		return daemon.Run(daemon.Options{
			Config: cfg,
			Port:   daemonPort,
		})
	},
}

func init() {
	daemonCmd.Flags().IntVar(&daemonPort, "port", 0, "WebDAV port override (default: from config)")
	daemonCmd.Flags().BoolVar(&daemonMount, "mount", false, "enable optional WebDAV mount mode for this daemon run")
}
