package subagent

import (
	"bufio"
	"bytes"
	"strings"
)

type Status struct {
	Path        string            `json:"path,omitempty"`
	Parsed      bool              `json:"parsed"`
	Status      string            `json:"status,omitempty"`
	KnownStatus bool              `json:"known_status"`
	IsComplete  bool              `json:"is_complete"`
	UpdatedAt   string            `json:"updated_at,omitempty"`
	Task        string            `json:"task,omitempty"`
	Summary     string            `json:"summary,omitempty"`
	ResultPath  string            `json:"result_path,omitempty"`
	Fields      map[string]string `json:"fields,omitempty"`
}

func Parse(path string, data []byte) Status {
	out := Status{
		Path:   path,
		Fields: map[string]string{},
	}

	scanner := bufio.NewScanner(bytes.NewReader(data))
	inFence := false
	started := false
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if isFenceDelimiter(line) {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if !started && isIgnorableStatusPreamble(line) {
			continue
		}
		line = trimBullet(line)
		key, value, ok := splitField(line)
		if !ok {
			if !started {
				out.Fields = nil
				return out
			}
			continue
		}
		started = true
		out.Parsed = true
		out.Fields[key] = value
		switch key {
		case "status":
			out.Status = strings.TrimSpace(strings.ToLower(value))
			out.KnownStatus = isKnownStatus(out.Status)
			out.IsComplete = out.Status == "complete"
		case "updated_at":
			out.UpdatedAt = value
		case "task":
			out.Task = value
		case "summary":
			out.Summary = value
		case "result_path":
			out.ResultPath = value
		}
	}

	if len(out.Fields) == 0 {
		out.Fields = nil
	}
	return out
}

func isFenceDelimiter(line string) bool {
	return strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~")
}

func isIgnorableStatusPreamble(line string) bool {
	line = strings.TrimSpace(line)
	if line == "" {
		return true
	}
	return strings.HasPrefix(line, "#")
}

func trimBullet(line string) string {
	line = strings.TrimSpace(line)
	switch {
	case strings.HasPrefix(line, "- "):
		return strings.TrimSpace(strings.TrimPrefix(line, "- "))
	case strings.HasPrefix(line, "* "):
		return strings.TrimSpace(strings.TrimPrefix(line, "* "))
	default:
		return line
	}
}

func splitField(line string) (string, string, bool) {
	idx := strings.Index(line, ":")
	if idx <= 0 {
		return "", "", false
	}
	key := normalizeKey(line[:idx])
	if key == "" {
		return "", "", false
	}
	return key, strings.TrimSpace(line[idx+1:]), true
}

func normalizeKey(raw string) string {
	raw = strings.TrimSpace(strings.ToLower(raw))
	raw = strings.ReplaceAll(raw, "-", "_")
	if raw == "" {
		return ""
	}
	for _, r := range raw {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
			return ""
		}
	}
	return raw
}

func isKnownStatus(s string) bool {
	switch s {
	case "pending", "in_progress", "blocked", "complete":
		return true
	default:
		return false
	}
}
