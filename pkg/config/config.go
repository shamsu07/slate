package config

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/shxms/slate/internal/fileutil"
)

var Version = "dev"

const (
	DefaultMountPoint = "slate"
	DefaultWebDAVPort = 36587
	DBFileName        = "slate.db"
	PIDFileName       = "slate.pid"
	ConfigFileName    = "config.json"
)

type Config struct {
	SlateDir         string                 `json:"slate_dir"`
	MountEnabled     bool                   `json:"mount_enabled,omitempty"`
	MountPoint       string                 `json:"mount_point"`
	WebDAVPort       int                    `json:"webdav_port"`
	AllowHTTPActions bool                   `json:"allow_http_actions,omitempty"`
	ActionPolicy     ActionPolicy           `json:"action_policy,omitempty"`
	AuthProfiles     map[string]AuthProfile `json:"auth_profiles,omitempty"`
}

type ActionPolicy struct {
	AllowedExecCommands []string `json:"allowed_exec_commands,omitempty"`
	AllowedExecRoots    []string `json:"allowed_exec_roots,omitempty"`
	MaxExecTimeoutMS    int      `json:"max_exec_timeout_ms,omitempty"`
	MaxHTTPTimeoutMS    int      `json:"max_http_timeout_ms,omitempty"`
}

type AuthProfile struct {
	Type   string `json:"type"`
	EnvVar string `json:"env_var,omitempty"`
	Header string `json:"header,omitempty"`
	Prefix string `json:"prefix,omitempty"`
}

func DefaultSlateDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ".slate"
	}
	return filepath.Join(home, ".slate")
}

func DefaultMountPointPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return DefaultMountPoint
	}
	return filepath.Join(home, DefaultMountPoint)
}

func DefaultConfig() Config {
	return Config{
		SlateDir:     DefaultSlateDir(),
		MountEnabled: false,
		MountPoint:   DefaultMountPointPath(),
		WebDAVPort:   DefaultWebDAVPort,
	}
}

func (c Config) DBPath() string {
	return filepath.Join(c.SlateDir, DBFileName)
}

func (c Config) PIDPath() string {
	return filepath.Join(c.SlateDir, PIDFileName)
}

func (c Config) ConfigPath() string {
	return filepath.Join(c.SlateDir, ConfigFileName)
}

func (c Config) MountsDir() string {
	return filepath.Join(c.SlateDir, "mounts")
}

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

	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}
	if slateDir != "" {
		cfg.SlateDir = slateDir
	}
	return cfg, nil
}

func (c Config) Save() error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WritePrivateFile(c.ConfigPath(), data)
}
