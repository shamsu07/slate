package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
	SlateDir         string `json:"slate_dir"`
	MountPoint       string `json:"mount_point"`
	WebDAVPort       int    `json:"webdav_port"`
	AllowHTTPActions bool   `json:"allow_http_actions,omitempty"`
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
		SlateDir:   DefaultSlateDir(),
		MountPoint: DefaultMountPointPath(),
		WebDAVPort: DefaultWebDAVPort,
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
	return writePrivateFile(c.ConfigPath(), data)
}

func writePrivateFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename temp config: %w", err)
	}
	cleanup = false
	return nil
}
