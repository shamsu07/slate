package mounted

import (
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

func (p *Provider) Prefix() string { return "mnt" }

func (p *Provider) Stat(sessionID, relPath string) (*state.FileMeta, error) {
	return p.registry.StatMounted(sessionID, relPath)
}

func (p *Provider) List(sessionID, dirPath string) ([]state.DirEntry, error) {
	return p.registry.ListMounted(sessionID, dirPath)
}

func (p *Provider) Read(sessionID, relPath string) ([]byte, error) {
	return p.registry.ReadMounted(sessionID, relPath)
}

func (p *Provider) Write(sessionID, relPath string, data []byte) (state.CommitID, error) {
	if err := p.registry.WriteMounted(sessionID, relPath, data); err != nil {
		return "", err
	}
	meta, err := p.registry.StatMounted(sessionID, relPath)
	if err != nil {
		return "", err
	}
	return meta.CommitID, nil
}

func (p *Provider) Delete(sessionID, relPath string) (state.CommitID, error) {
	return "", p.registry.DeleteMounted(sessionID, relPath)
}
