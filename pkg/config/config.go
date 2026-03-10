// Package config defines the persisted operator-facing Slate configuration.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/shxms/slate/internal/fileutil"
)

// Version is injected at build time.
var Version = "dev"

const (
	DefaultMountPoint = "slate"
	DefaultWebDAVPort = 36587
	DBFileName        = "slate.db"
	PIDFileName       = "slate.pid"
	ConfigFileName    = "config.json"
)

// Config is the persisted daemon and CLI configuration.
type Config struct {
	SlateDir         string                 `json:"slate_dir"`
	MountEnabled     bool                   `json:"mount_enabled,omitempty"`
	MountPoint       string                 `json:"mount_point"`
	WebDAVPort       int                    `json:"webdav_port"`
	AllowExecActions bool                   `json:"allow_exec_actions,omitempty"`
	AllowHTTPActions bool                   `json:"allow_http_actions,omitempty"`
	ActionPolicy     ActionPolicy           `json:"action_policy,omitempty"`
	AuthProfiles     map[string]AuthProfile `json:"auth_profiles,omitempty"`
}

// ActionPolicy constrains the native action surface.
type ActionPolicy struct {
	AllowedExecCommands []string `json:"allowed_exec_commands,omitempty"`
	AllowedExecRoots    []string `json:"allowed_exec_roots,omitempty"`
	MaxExecTimeoutMS    int      `json:"max_exec_timeout_ms,omitempty"`
	MaxHTTPTimeoutMS    int      `json:"max_http_timeout_ms,omitempty"`
}

// AuthProfile describes one secret reference used by a mounted API manifest.
type AuthProfile struct {
	Type   string `json:"type"`
	EnvVar string `json:"env_var,omitempty"`
	Header string `json:"header,omitempty"`
	Prefix string `json:"prefix,omitempty"`
}

// DefaultSlateDir returns the default Slate state directory.
func DefaultSlateDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ".slate"
	}
	return filepath.Join(home, ".slate")
}

// DefaultMountPointPath returns the default optional WebDAV mount path.
func DefaultMountPointPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return DefaultMountPoint
	}
	return filepath.Join(home, DefaultMountPoint)
}

// DefaultConfig returns the secure-by-default local runtime configuration.
func DefaultConfig() Config {
	return Config{
		SlateDir:     DefaultSlateDir(),
		MountEnabled: false,
		MountPoint:   DefaultMountPointPath(),
		WebDAVPort:   DefaultWebDAVPort,
	}
}

// DBPath returns the SQLite database path.
func (c Config) DBPath() string {
	return filepath.Join(c.SlateDir, DBFileName)
}

// PIDPath returns the daemon PID file path.
func (c Config) PIDPath() string {
	return filepath.Join(c.SlateDir, PIDFileName)
}

// ConfigPath returns the config JSON path.
func (c Config) ConfigPath() string {
	return filepath.Join(c.SlateDir, ConfigFileName)
}

// MountsDir returns the mounted API manifest directory.
func (c Config) MountsDir() string {
	return filepath.Join(c.SlateDir, "mounts")
}

// Load reads config from disk and rejects unknown fields.
func Load(slateDir string) (Config, error) {
	cfg := DefaultConfig()
	if slateDir != "" {
		cfg.SlateDir = slateDir
	}

	data, err := os.ReadFile(cfg.ConfigPath())
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}

	if err := fileutil.DecodeJSONStrict(data, &cfg); err != nil {
		return cfg, err
	}
	if slateDir != "" {
		cfg.SlateDir = slateDir
	}
	return cfg, nil
}

// Save writes config to disk atomically.
func (c Config) Save() error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WritePrivateFile(c.ConfigPath(), append(data, '\n'))
}
