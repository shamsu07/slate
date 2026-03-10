package mountapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/shxms/slate/internal/fileutil"
	"github.com/shxms/slate/pkg/config"
)

const ManifestVersion = 1

type Manifest struct {
	Version     int            `json:"version"`
	Name        string         `json:"name"`
	Kind        string         `json:"kind"`
	Description string         `json:"description,omitempty"`
	BaseURL     string         `json:"base_url"`
	AuthProfile string         `json:"auth_profile,omitempty"`
	CacheTTLMS  int            `json:"cache_ttl_ms,omitempty"`
	Collections []Collection   `json:"collections,omitempty"`
	Resources   []Resource     `json:"resources,omitempty"`
	Queries     []JobOperation `json:"queries,omitempty"`
	Actions     []JobOperation `json:"actions,omitempty"`
}

type Collection struct {
	Path            string            `json:"path"`
	Method          string            `json:"method,omitempty"`
	RemotePath      string            `json:"remote_path"`
	Description     string            `json:"description,omitempty"`
	Query           map[string]string `json:"query,omitempty"`
	Headers         map[string]string `json:"headers,omitempty"`
	ItemsField      string            `json:"items_field,omitempty"`
	ItemIDField     string            `json:"item_id_field"`
	ItemPathSegment string            `json:"item_path_segment,omitempty"`
	TitleField      string            `json:"title_field,omitempty"`
	BodyField       string            `json:"body_field,omitempty"`
	SummaryFields   []string          `json:"summary_fields,omitempty"`
	CacheTTLMS      int               `json:"cache_ttl_ms,omitempty"`
}

type Resource struct {
	Path          string            `json:"path"`
	Method        string            `json:"method,omitempty"`
	RemotePath    string            `json:"remote_path"`
	Description   string            `json:"description,omitempty"`
	Query         map[string]string `json:"query,omitempty"`
	Headers       map[string]string `json:"headers,omitempty"`
	TitleField    string            `json:"title_field,omitempty"`
	BodyField     string            `json:"body_field,omitempty"`
	SummaryFields []string          `json:"summary_fields,omitempty"`
	CacheTTLMS    int               `json:"cache_ttl_ms,omitempty"`
}

type JobOperation struct {
	Name        string            `json:"name"`
	TargetDir   string            `json:"target_dir,omitempty"`
	Method      string            `json:"method"`
	RemotePath  string            `json:"remote_path"`
	Description string            `json:"description,omitempty"`
	Query       map[string]string `json:"query,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	InputSchema json.RawMessage   `json:"input_schema,omitempty"`
	TimeoutMS   int               `json:"timeout_ms,omitempty"`
}

func LoadAll(cfg config.Config) ([]Manifest, error) {
	return loadAll(cfg, false)
}

func LoadAllLenient(cfg config.Config) ([]Manifest, error) {
	return loadAll(cfg, true)
}

func loadAll(cfg config.Config, ignoreInvalid bool) ([]Manifest, error) {
	entries, err := os.ReadDir(cfg.MountsDir())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("reading mounts dir: %w", err)
	}

	var manifests []Manifest
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		manifest, err := LoadPath(filepath.Join(cfg.MountsDir(), entry.Name()))
		if err != nil {
			if ignoreInvalid {
				continue
			}
			return nil, err
		}
		manifests = append(manifests, manifest)
	}
	sort.Slice(manifests, func(i, j int) bool {
		return manifests[i].Name < manifests[j].Name
	})
	return manifests, nil
}

func Load(cfg config.Config, name string) (Manifest, error) {
	if err := validateMountName(name); err != nil {
		return Manifest{}, err
	}
	return LoadPath(filepath.Join(cfg.MountsDir(), name+".json"))
}

func LoadPath(path string) (Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, err
	}
	var manifest Manifest
	if err := fileutil.DecodeJSONStrict(data, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("decoding mount manifest %s: %w", path, err)
	}
	if err := manifest.Validate(); err != nil {
		return Manifest{}, fmt.Errorf("validating mount manifest %s: %w", path, err)
	}
	return manifest, nil
}

func Save(cfg config.Config, manifest Manifest) error {
	if err := manifest.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.MountsDir(), 0700); err != nil {
		return fmt.Errorf("creating mounts dir: %w", err)
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding mount manifest: %w", err)
	}
	if err := fileutil.WritePrivateFile(filepath.Join(cfg.MountsDir(), manifest.Name+".json"), append(data, '\n')); err != nil {
		return fmt.Errorf("writing mount manifest: %w", err)
	}
	return nil
}

func Delete(cfg config.Config, name string) error {
	if err := validateMountName(name); err != nil {
		return err
	}
	path := filepath.Join(cfg.MountsDir(), name+".json")
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("removing mount manifest: %w", err)
	}
	return nil
}

func (m *Manifest) Validate() error {
	if m == nil {
		return errors.New("mount manifest is required")
	}
	if m.Version == 0 {
		m.Version = ManifestVersion
	}
	if m.Version != ManifestVersion {
		return fmt.Errorf("unsupported manifest version %d", m.Version)
	}
	if err := validateMountName(m.Name); err != nil {
		return err
	}
	m.Kind = strings.ToLower(strings.TrimSpace(m.Kind))
	if m.Kind == "" {
		m.Kind = "rest"
	}
	if m.Kind != "rest" {
		return fmt.Errorf("unsupported mount kind %q", m.Kind)
	}
	if strings.TrimSpace(m.BaseURL) == "" {
		return errors.New("base_url is required")
	}
	if m.CacheTTLMS < 0 {
		return errors.New("cache_ttl_ms must be >= 0")
	}
	if len(m.Collections) == 0 && len(m.Resources) == 0 && len(m.Queries) == 0 && len(m.Actions) == 0 {
		return errors.New("manifest must define at least one resource, collection, query, or action")
	}

	paths := make(map[string]string)
	for i := range m.Collections {
		if err := m.Collections[i].validate(); err != nil {
			return fmt.Errorf("collections[%d]: %w", i, err)
		}
		if prev, ok := paths[m.Collections[i].Path]; ok {
			return fmt.Errorf("path %q already used by %s", m.Collections[i].Path, prev)
		}
		paths[m.Collections[i].Path] = "collection"
	}
	for i := range m.Resources {
		if err := m.Resources[i].validate(); err != nil {
			return fmt.Errorf("resources[%d]: %w", i, err)
		}
		if prev, ok := paths[m.Resources[i].Path]; ok {
			return fmt.Errorf("path %q already used by %s", m.Resources[i].Path, prev)
		}
		paths[m.Resources[i].Path] = "resource"
	}
	if err := validateJobOperations("queries", m.Queries); err != nil {
		return err
	}
	if err := validateJobOperations("actions", m.Actions); err != nil {
		return err
	}
	return nil
}

func (c *Collection) validate() error {
	if c == nil {
		return errors.New("collection is required")
	}
	path, err := normalizeRelativePattern(c.Path)
	if err != nil {
		return fmt.Errorf("path: %w", err)
	}
	c.Path = path
	method, err := normalizeMethod(c.Method, "GET")
	if err != nil {
		return fmt.Errorf("method: %w", err)
	}
	c.Method = method
	remotePath, err := normalizeRemotePath(c.RemotePath)
	if err != nil {
		return fmt.Errorf("remote_path: %w", err)
	}
	c.RemotePath = remotePath
	if strings.TrimSpace(c.ItemIDField) == "" {
		return errors.New("item_id_field is required")
	}
	itemPath := c.ItemPathSegment
	if strings.TrimSpace(itemPath) == "" {
		itemPath = "{" + c.ItemIDField + "}"
	}
	if err := validateRelativeSegmentTemplate(itemPath); err != nil {
		return fmt.Errorf("item_path_segment: %w", err)
	}
	c.ItemPathSegment = itemPath
	if c.CacheTTLMS < 0 {
		return errors.New("cache_ttl_ms must be >= 0")
	}
	return nil
}

func (r *Resource) validate() error {
	if r == nil {
		return errors.New("resource is required")
	}
	path, err := normalizeRelativePattern(r.Path)
	if err != nil {
		return fmt.Errorf("path: %w", err)
	}
	r.Path = path
	method, err := normalizeMethod(r.Method, "GET")
	if err != nil {
		return fmt.Errorf("method: %w", err)
	}
	r.Method = method
	remotePath, err := normalizeRemotePath(r.RemotePath)
	if err != nil {
		return fmt.Errorf("remote_path: %w", err)
	}
	r.RemotePath = remotePath
	if r.CacheTTLMS < 0 {
		return errors.New("cache_ttl_ms must be >= 0")
	}
	return nil
}

func validateJobOperations(kind string, ops []JobOperation) error {
	seen := make(map[string]bool, len(ops))
	for i := range ops {
		op := &ops[i]
		if strings.TrimSpace(op.Name) == "" {
			return fmt.Errorf("%s[%d]: name is required", kind, i)
		}
		if !isSimpleName(op.Name) {
			return fmt.Errorf("%s[%d]: invalid name %q", kind, i, op.Name)
		}
		if seen[op.Name+"@"+op.TargetDir] {
			return fmt.Errorf("%s[%d]: duplicate operation %q for target_dir %q", kind, i, op.Name, op.TargetDir)
		}
		seen[op.Name+"@"+op.TargetDir] = true
		targetDir, err := normalizeRelativeTargetDir(op.TargetDir)
		if err != nil {
			return fmt.Errorf("%s[%d]: target_dir: %w", kind, i, err)
		}
		op.TargetDir = targetDir
		method, err := normalizeMethod(op.Method, "")
		if err != nil {
			return fmt.Errorf("%s[%d]: method: %w", kind, i, err)
		}
		op.Method = method
		remotePath, err := normalizeRemotePath(op.RemotePath)
		if err != nil {
			return fmt.Errorf("%s[%d]: remote_path: %w", kind, i, err)
		}
		op.RemotePath = remotePath
		if op.TimeoutMS < 0 {
			return fmt.Errorf("%s[%d]: timeout_ms must be >= 0", kind, i)
		}
		if len(op.InputSchema) > 0 {
			var tmp any
			if err := json.Unmarshal(op.InputSchema, &tmp); err != nil {
				return fmt.Errorf("%s[%d]: input_schema: %w", kind, i, err)
			}
		}
	}
	return nil
}

func normalizeRelativePattern(raw string) (string, error) {
	pattern, err := normalizeTemplate(raw, true)
	if err != nil {
		return "", err
	}
	if strings.Contains(pattern, ".actions") || strings.Contains(pattern, ".queries") {
		return "", errors.New("reserved segments .actions and .queries are not allowed in resource paths")
	}
	return pattern, nil
}

func normalizeRelativeTargetDir(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "." {
		return "", nil
	}
	return normalizeTemplate(raw, true)
}

func normalizeRemotePath(raw string) (string, error) {
	return normalizeTemplate(raw, false)
}

func normalizeTemplate(raw string, relative bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("value is required")
	}
	trimmed := strings.Trim(raw, "/")
	if !relative {
		trimmed = "/" + trimmed
	}
	if relative && strings.HasPrefix(raw, "/") {
		trimmed = strings.Trim(raw, "/")
	}
	if trimmed == "" {
		if relative {
			return "", errors.New("path must not be empty")
		}
		return "/", nil
	}
	if _, err := parseTemplate(trimmed, !relative); err != nil {
		return "", err
	}
	return trimmed, nil
}

func validateRelativeSegmentTemplate(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return errors.New("value is required")
	}
	if strings.Contains(raw, "/") {
		return errors.New("must be a single path segment")
	}
	_, err := parseTemplate(raw, false)
	return err
}

func normalizeMethod(raw, fallback string) (string, error) {
	method := strings.ToUpper(strings.TrimSpace(raw))
	if method == "" {
		method = fallback
	}
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD":
		return method, nil
	case "":
		return "", errors.New("method is required")
	default:
		return "", fmt.Errorf("unsupported method %q", method)
	}
}

func validateMountName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("mount name is required")
	}
	for i, r := range name {
		if i == 0 {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
				return fmt.Errorf("invalid mount name %q", name)
			}
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' && r != '.' {
			return fmt.Errorf("invalid mount name %q", name)
		}
	}
	return nil
}

func isSimpleName(name string) bool {
	for i, r := range name {
		if i == 0 {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
				return false
			}
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' && r != '.' {
			return false
		}
	}
	return true
}
