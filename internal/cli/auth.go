package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var (
	authJSON   bool
	authEnvVar string
	authHeader string
	authPrefix string
)

var authCmd = &cobra.Command{
	Use:   "auth",
	Short: "Manage local Slate auth profiles for mounted APIs",
}

var authAddHeaderEnvCmd = &cobra.Command{
	Use:   "add-header-env <name>",
	Short: "Store a header-from-env auth profile",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if strings.TrimSpace(authEnvVar) == "" {
			return fmt.Errorf("--env is required")
		}
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		engine, err := openBootstrappedEngine(cfg)
		if err != nil {
			return err
		}
		_ = engine.Close()

		if cfg.AuthProfiles == nil {
			cfg.AuthProfiles = make(map[string]config.AuthProfile)
		}
		cfg.AuthProfiles[args[0]] = config.AuthProfile{
			Type:   "header_env",
			EnvVar: authEnvVar,
			Header: authHeader,
			Prefix: authPrefix,
		}
		if err := cfg.Save(); err != nil {
			return fmt.Errorf("saving config: %w", err)
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Saved auth profile %s\n", args[0])
		return nil
	},
}

var authListCmd = &cobra.Command{
	Use:   "list",
	Short: "List configured auth profiles",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		if authJSON {
			data, err := json.MarshalIndent(cfg.AuthProfiles, "", "  ")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(data))
			return err
		}
		if len(cfg.AuthProfiles) == 0 {
			fmt.Fprintln(cmd.OutOrStdout(), "No auth profiles configured")
			return nil
		}
		names := make([]string, 0, len(cfg.AuthProfiles))
		for name := range cfg.AuthProfiles {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			profile := cfg.AuthProfiles[name]
			fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\t%s\n", name, profile.Type, profile.EnvVar)
		}
		return nil
	},
}

var authInspectCmd = &cobra.Command{
	Use:   "inspect <name>",
	Short: "Inspect one auth profile without exposing secret values",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		profile, ok := cfg.AuthProfiles[args[0]]
		if !ok {
			return fmt.Errorf("auth profile %q not found", args[0])
		}
		payload := map[string]any{
			"name":    args[0],
			"type":    profile.Type,
			"env_var": profile.EnvVar,
			"header":  defaultString(profile.Header, "Authorization"),
			"prefix":  profile.Prefix,
			"ready":   strings.TrimSpace(os.Getenv(profile.EnvVar)) != "",
		}
		if authJSON {
			data, err := json.MarshalIndent(payload, "", "  ")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(data))
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "name: %s\n", args[0])
		fmt.Fprintf(cmd.OutOrStdout(), "type: %s\n", profile.Type)
		fmt.Fprintf(cmd.OutOrStdout(), "env_var: %s\n", profile.EnvVar)
		fmt.Fprintf(cmd.OutOrStdout(), "header: %s\n", defaultString(profile.Header, "Authorization"))
		if profile.Prefix != "" {
			fmt.Fprintf(cmd.OutOrStdout(), "prefix: %s\n", profile.Prefix)
		}
		fmt.Fprintf(cmd.OutOrStdout(), "ready: %t\n", strings.TrimSpace(os.Getenv(profile.EnvVar)) != "")
		return nil
	},
}

var authRemoveCmd = &cobra.Command{
	Use:   "rm <name>",
	Short: "Remove one auth profile",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		if _, ok := cfg.AuthProfiles[args[0]]; !ok {
			return fmt.Errorf("auth profile %q not found", args[0])
		}
		delete(cfg.AuthProfiles, args[0])
		if err := cfg.Save(); err != nil {
			return fmt.Errorf("saving config: %w", err)
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Removed auth profile %s\n", args[0])
		return nil
	},
}

func init() {
	authAddHeaderEnvCmd.Flags().StringVar(&authEnvVar, "env", "", "environment variable holding the secret value")
	authAddHeaderEnvCmd.Flags().StringVar(&authHeader, "header", "Authorization", "header name to populate")
	authAddHeaderEnvCmd.Flags().StringVar(&authPrefix, "prefix", "", "optional prefix such as Bearer")
	authListCmd.Flags().BoolVar(&authJSON, "json", false, "print machine-readable JSON")
	authInspectCmd.Flags().BoolVar(&authJSON, "json", false, "print machine-readable JSON")

	authCmd.AddCommand(authAddHeaderEnvCmd)
	authCmd.AddCommand(authListCmd)
	authCmd.AddCommand(authInspectCmd)
	authCmd.AddCommand(authRemoveCmd)
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
