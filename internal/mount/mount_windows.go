package mount

import (
	"fmt"
	"os/exec"
	"strings"
)

func Mount(url, mountPoint string) (Result, error) {
	drive, err := windowsDriveMountPoint(mountPoint)
	if err != nil {
		return Result{}, err
	}

	cmd := exec.Command("net", "use", drive, url)
	if err := cmd.Run(); err == nil {
		fmt.Printf("Mounted WebDAV as %s\n", drive)
		return Result{
			Status:     StatusMounted,
			MountPoint: drive,
			CanUnmount: true,
		}, nil
	} else {
		fmt.Printf("Auto-mount failed. To mount manually:\n")
		fmt.Printf("  net use %s %s\n", drive, url)
		fmt.Printf("Or map a network drive in File Explorer to: %s\n", url)
		return Result{}, fmt.Errorf("net use mount: %w", err)
	}
}

func Unmount(url, mountPoint string) error {
	drive, err := windowsDriveMountPoint(mountPoint)
	if err != nil {
		return err
	}
	cmd := exec.Command("net", "use", drive, "/delete", "/y")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("net use delete: %w", err)
	}
	return nil
}

func windowsDriveMountPoint(mountPoint string) (string, error) {
	trimmed := strings.TrimSpace(strings.TrimSuffix(mountPoint, `\`))
	if len(trimmed) == 2 && trimmed[1] == ':' {
		return strings.ToUpper(trimmed), nil
	}
	return "", fmt.Errorf("mount_point %q must be a drive letter like S: on Windows", mountPoint)
}
