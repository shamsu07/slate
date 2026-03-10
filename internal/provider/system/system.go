package system

import (
	"fmt"

	"github.com/shxms/slate/internal/mountapi"
	"github.com/shxms/slate/internal/provider"
	"github.com/shxms/slate/internal/state"
)

var _ provider.Provider = (*Provider)(nil)

type Provider struct {
	registry *mountapi.Registry
}

func New(registry *mountapi.Registry) *Provider {
	return &Provider{registry: registry}
}

func (p *Provider) Prefix() string { return "sys" }

func (p *Provider) Stat(sessionID, relPath string) (*state.FileMeta, error) {
	return p.registry.StatSystem(sessionID, relPath)
}

func (p *Provider) List(sessionID, dirPath string) ([]state.DirEntry, error) {
	return p.registry.ListSystem(sessionID, dirPath)
}

func (p *Provider) Read(sessionID, relPath string) ([]byte, error) {
	return p.registry.ReadSystem(sessionID, relPath)
}

func (p *Provider) Write(sessionID, relPath string, data []byte) (state.CommitID, error) {
	return "", fmt.Errorf("%w: /sys is read-only", state.ErrPathInvalid)
}

func (p *Provider) Delete(sessionID, relPath string) (state.CommitID, error) {
	return "", fmt.Errorf("%w: /sys is read-only", state.ErrPathInvalid)
}
