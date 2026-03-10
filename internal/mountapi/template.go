package mountapi

import (
	"fmt"
	"net/url"
	"path"
	"sort"
	"strings"
)

type templatePart struct {
	Literal string
	Param   string
}

type pathTemplate struct {
	Raw      string
	Absolute bool
	Segments []templatePart
}

func parseTemplate(raw string, absolute bool) (pathTemplate, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return pathTemplate{}, fmt.Errorf("path is required")
	}
	if absolute {
		if !strings.HasPrefix(raw, "/") {
			return pathTemplate{}, fmt.Errorf("path %q must start with /", raw)
		}
		raw = strings.Trim(raw, "/")
	} else {
		raw = strings.Trim(raw, "/")
	}
	if raw == "" {
		return pathTemplate{Raw: raw, Absolute: absolute}, nil
	}

	segments := strings.Split(raw, "/")
	parts := make([]templatePart, 0, len(segments))
	seenParams := make(map[string]bool)
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			return pathTemplate{}, fmt.Errorf("invalid path segment %q", segment)
		}
		part, err := parseTemplateSegment(segment)
		if err != nil {
			return pathTemplate{}, err
		}
		if part.Param != "" {
			if seenParams[part.Param] {
				return pathTemplate{}, fmt.Errorf("duplicate template parameter %q", part.Param)
			}
			seenParams[part.Param] = true
		}
		parts = append(parts, part)
	}
	return pathTemplate{Raw: raw, Absolute: absolute, Segments: parts}, nil
}

func parseTemplateSegment(segment string) (templatePart, error) {
	if strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") && len(segment) > 2 {
		param := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(segment, "{"), "}"))
		if !isSimpleName(param) {
			return templatePart{}, fmt.Errorf("invalid template parameter %q", param)
		}
		return templatePart{Param: param}, nil
	}
	if strings.Contains(segment, "{") || strings.Contains(segment, "}") {
		return templatePart{}, fmt.Errorf("invalid template segment %q", segment)
	}
	return templatePart{Literal: segment}, nil
}

func (t pathTemplate) Match(relPath string) (map[string]string, bool) {
	relPath = strings.Trim(relPath, "/")
	if relPath == "" && len(t.Segments) == 0 {
		return map[string]string{}, true
	}
	segments := splitRelPath(relPath)
	if len(segments) != len(t.Segments) {
		return nil, false
	}
	params := make(map[string]string)
	for i, part := range t.Segments {
		if part.Param != "" {
			params[part.Param] = segments[i]
			continue
		}
		if part.Literal != segments[i] {
			return nil, false
		}
	}
	return params, true
}

func (t pathTemplate) ParentMatches(relDir string) (map[string]string, bool) {
	relDir = strings.Trim(relDir, "/")
	dirSegs := splitRelPath(relDir)
	if len(dirSegs) >= len(t.Segments) {
		return nil, false
	}
	params := make(map[string]string)
	for i := 0; i < len(dirSegs); i++ {
		part := t.Segments[i]
		if part.Param != "" {
			params[part.Param] = dirSegs[i]
			continue
		}
		if part.Literal != dirSegs[i] {
			return nil, false
		}
	}
	return params, true
}

func (t pathTemplate) ChildLiteral(relDir string) (string, bool) {
	if _, ok := t.ParentMatches(relDir); !ok {
		return "", false
	}
	dirSegs := splitRelPath(relDir)
	part := t.Segments[len(dirSegs)]
	if part.Param != "" {
		return "", false
	}
	return part.Literal, true
}

func (t pathTemplate) Render(params map[string]string) (string, error) {
	segments := make([]string, 0, len(t.Segments))
	for _, part := range t.Segments {
		if part.Param != "" {
			value := strings.TrimSpace(params[part.Param])
			if value == "" {
				return "", fmt.Errorf("missing template parameter %q", part.Param)
			}
			if strings.Contains(value, "/") {
				return "", fmt.Errorf("template parameter %q must not contain /", part.Param)
			}
			segments = append(segments, path.Clean("/" + value)[1:])
			continue
		}
		segments = append(segments, part.Literal)
	}
	rendered := strings.Join(segments, "/")
	if t.Absolute {
		return "/" + rendered, nil
	}
	return rendered, nil
}

func splitRelPath(relPath string) []string {
	relPath = strings.Trim(relPath, "/")
	if relPath == "" {
		return nil
	}
	return strings.Split(relPath, "/")
}

func renderQuery(values map[string]string, params map[string]string) (string, error) {
	if len(values) == 0 {
		return "", nil
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	query := url.Values{}
	for _, key := range keys {
		rendered, err := interpolateString(values[key], params)
		if err != nil {
			return "", err
		}
		query.Set(key, rendered)
	}
	return query.Encode(), nil
}

func interpolateString(raw string, values map[string]string) (string, error) {
	if !strings.Contains(raw, "${") {
		return raw, nil
	}
	var out strings.Builder
	for len(raw) > 0 {
		start := strings.Index(raw, "${")
		if start == -1 {
			out.WriteString(raw)
			break
		}
		out.WriteString(raw[:start])
		raw = raw[start+2:]
		end := strings.Index(raw, "}")
		if end == -1 {
			return "", fmt.Errorf("unterminated placeholder")
		}
		key := raw[:end]
		value, ok := values[key]
		if !ok {
			return "", fmt.Errorf("missing placeholder %q", key)
		}
		out.WriteString(value)
		raw = raw[end+1:]
	}
	return out.String(), nil
}
