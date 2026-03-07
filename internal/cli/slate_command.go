package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/shxms/slate/internal/state"
)

var (
	execLookPath           = exec.LookPath
	osExecutable           = os.Executable
	processArg0            = func() string { return os.Args[0] }
	lookupSlateOnPath      = execLookPath
	currentSlateExecutable = osExecutable
	currentSlateArg0       = processArg0
)

func slateCommand(slateDir, workspaceID string) string {
	var parts []string
	parts = append(parts, preferredSlateInvocation())
	if slateDir != "" {
		parts = append(parts, fmt.Sprintf("--slate-dir %q", slateDir))
	}
	if workspaceID != "" && workspaceID != state.BaseWorkspaceID {
		parts = append(parts, fmt.Sprintf("--workspace %s", workspaceID))
	}
	return strings.Join(parts, " ")
}

func preferredSlateInvocation() string {
	if path := currentSlateBinaryPath(); path != "" {
		return fmt.Sprintf("%q", path)
	}
	if _, ok := slateOnPath(); ok {
		return "slate"
	}
	return directSlateInvocationHint()
}

func currentSlateBinaryPath() string {
	arg0 := strings.TrimSpace(currentSlateArg0())
	if arg0 == "" {
		return ""
	}

	base := strings.ToLower(filepath.Base(arg0))
	if base != "slate" && base != "slate.exe" {
		return ""
	}

	path, err := currentSlateExecutable()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(path)
}

func slateOnPath() (string, bool) {
	path, err := lookupSlateOnPath("slate")
	if err != nil {
		return "", false
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return "", false
	}
	return path, true
}

func directSlateInvocationHint() string {
	if path := currentSlateBinaryPath(); path != "" {
		return fmt.Sprintf("%q", path)
	}
	return "./bin/slate"
}

func usesBareSlateInvocation() bool {
	return preferredSlateInvocation() == "slate"
}
