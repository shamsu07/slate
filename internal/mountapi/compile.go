package mountapi

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/pkg/config"
)

const (
	defaultCacheTTL   = 60 * time.Second
	defaultJobTimeout = 30 * time.Second
)

type Registry struct {
	cfg    config.Config
	engine *state.Engine
	mounts map[string]*compiledMount
	locks  sync.Map
}

type compiledMount struct {
	Manifest    Manifest
	Collections []compiledCollection
	Resources   []compiledResource
	Queries     []compiledJobOperation
	Actions     []compiledJobOperation
}

type compiledCollection struct {
	Def        Collection
	Path       pathTemplate
	RemotePath pathTemplate
	TTL        time.Duration
}

type compiledResource struct {
	Def        Resource
	Path       pathTemplate
	RemotePath pathTemplate
	TTL        time.Duration
}

type compiledJobOperation struct {
	Def        JobOperation
	TargetDir  pathTemplate
	RemotePath pathTemplate
	Kind       string
	Timeout    time.Duration
}

func NewRegistry(cfg config.Config, engine *state.Engine) (*Registry, error) {
	manifests, err := LoadAllLenient(cfg)
	if err != nil {
		return nil, err
	}

	registry := &Registry{
		cfg:    cfg,
		engine: engine,
		mounts: make(map[string]*compiledMount, len(manifests)),
	}
	for _, manifest := range manifests {
		compiled, err := compileMount(manifest)
		if err != nil {
			return nil, err
		}
		registry.mounts[manifest.Name] = compiled
	}
	return registry, nil
}

func compileMount(manifest Manifest) (*compiledMount, error) {
	compiled := &compiledMount{Manifest: manifest}

	for _, collection := range manifest.Collections {
		pathTpl, err := parseTemplate(collection.Path, false)
		if err != nil {
			return nil, fmt.Errorf("mount %s collection %s: %w", manifest.Name, collection.Path, err)
		}
		remoteTpl, err := parseTemplate(collection.RemotePath, true)
		if err != nil {
			return nil, fmt.Errorf("mount %s collection %s: %w", manifest.Name, collection.Path, err)
		}
		compiled.Collections = append(compiled.Collections, compiledCollection{
			Def:        collection,
			Path:       pathTpl,
			RemotePath: remoteTpl,
			TTL:        ttlFor(manifest.CacheTTLMS, collection.CacheTTLMS),
		})
	}
	for _, resource := range manifest.Resources {
		pathTpl, err := parseTemplate(resource.Path, false)
		if err != nil {
			return nil, fmt.Errorf("mount %s resource %s: %w", manifest.Name, resource.Path, err)
		}
		remoteTpl, err := parseTemplate(resource.RemotePath, true)
		if err != nil {
			return nil, fmt.Errorf("mount %s resource %s: %w", manifest.Name, resource.Path, err)
		}
		compiled.Resources = append(compiled.Resources, compiledResource{
			Def:        resource,
			Path:       pathTpl,
			RemotePath: remoteTpl,
			TTL:        ttlFor(manifest.CacheTTLMS, resource.CacheTTLMS),
		})
	}
	for _, query := range manifest.Queries {
		targetTpl, err := parseTemplate(query.TargetDir, false)
		if err != nil {
			return nil, fmt.Errorf("mount %s query %s: %w", manifest.Name, query.Name, err)
		}
		remoteTpl, err := parseTemplate(query.RemotePath, true)
		if err != nil {
			return nil, fmt.Errorf("mount %s query %s: %w", manifest.Name, query.Name, err)
		}
		compiled.Queries = append(compiled.Queries, compiledJobOperation{
			Def:        query,
			TargetDir:  targetTpl,
			RemotePath: remoteTpl,
			Kind:       "query",
			Timeout:    timeoutFor(query.TimeoutMS),
		})
	}
	for _, action := range manifest.Actions {
		targetTpl, err := parseTemplate(action.TargetDir, false)
		if err != nil {
			return nil, fmt.Errorf("mount %s action %s: %w", manifest.Name, action.Name, err)
		}
		remoteTpl, err := parseTemplate(action.RemotePath, true)
		if err != nil {
			return nil, fmt.Errorf("mount %s action %s: %w", manifest.Name, action.Name, err)
		}
		compiled.Actions = append(compiled.Actions, compiledJobOperation{
			Def:        action,
			TargetDir:  targetTpl,
			RemotePath: remoteTpl,
			Kind:       "action",
			Timeout:    timeoutFor(action.TimeoutMS),
		})
	}

	sort.Slice(compiled.Collections, func(i, j int) bool { return compiled.Collections[i].Def.Path < compiled.Collections[j].Def.Path })
	sort.Slice(compiled.Resources, func(i, j int) bool { return compiled.Resources[i].Def.Path < compiled.Resources[j].Def.Path })
	sort.Slice(compiled.Queries, func(i, j int) bool { return compiled.Queries[i].Def.Name < compiled.Queries[j].Def.Name })
	sort.Slice(compiled.Actions, func(i, j int) bool { return compiled.Actions[i].Def.Name < compiled.Actions[j].Def.Name })
	return compiled, nil
}

func ttlFor(globalMS, localMS int) time.Duration {
	if localMS > 0 {
		return time.Duration(localMS) * time.Millisecond
	}
	if globalMS > 0 {
		return time.Duration(globalMS) * time.Millisecond
	}
	return defaultCacheTTL
}

func timeoutFor(ms int) time.Duration {
	if ms > 0 {
		return time.Duration(ms) * time.Millisecond
	}
	return defaultJobTimeout
}

func (r *Registry) MountNames() []string {
	names := make([]string, 0, len(r.mounts))
	for name := range r.mounts {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (r *Registry) Mount(name string) (*compiledMount, bool) {
	mount, ok := r.mounts[strings.TrimSpace(name)]
	return mount, ok
}

func (r *Registry) Refresh(sessionID, name, relPath string) error {
	_ = sessionID
	mount, ok := r.Mount(name)
	if !ok {
		return state.ErrNotFound
	}
	relPath = cleanRelPath(relPath)
	if relPath == "" {
		return r.materializeMountSystemFiles(name, mount, "")
	}
	parent, fileName := splitParentFile(relPath)
	switch fileName {
	case "data.json", "_meta.yaml", "summary.md":
		relPath = parent
	}
	if collection, params, ok := mount.matchCollection(relPath); ok {
		_, _ = r.engine.Delete(state.BaseWorkspaceID, nodeRecordPath(name, collection.Def.Path, params))
		return r.ensureCollectionSnapshot(state.BaseWorkspaceID, name, mount, collection, params)
	}
	if resource, params, ok := mount.matchResource(relPath); ok {
		_, _ = r.engine.Delete(state.BaseWorkspaceID, nodeRecordPath(name, resource.Def.Path, params))
		return r.ensureResourceSnapshot(state.BaseWorkspaceID, name, mount, resource, params)
	}
	return fmt.Errorf("%w: %s does not resolve to a refreshable mount node", state.ErrPathInvalid, relPath)
}
