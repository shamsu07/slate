package mount

import (
	"fmt"
	"os/exec"
)

func Mount(url, mountPoint string) error {
	// Try gio mount (unprivileged, needs D-Bus/GVFS)
	cmd := exec.Command("gio", "mount", "dav://"+stripScheme(url)+"/")
	if err := cmd.Run(); err == nil {
		fmt.Printf("Mounted via gio at dav://%s/\n", stripScheme(url))
		return nil
	} else {
		fmt.Printf("Auto-mount failed. To mount manually:\n")
		fmt.Printf("  gio mount dav://%s/\n", stripScheme(url))
		fmt.Printf("Or with sudo:\n")
		fmt.Printf("  sudo mount -t davfs %s %s\n", url, mountPoint)
		return fmt.Errorf("gio mount: %w", err)
	}
}

func Unmount(url, mountPoint string) error {
	// Try gio unmount
	cmd := exec.Command("gio", "mount", "-u", "dav://"+stripScheme(url)+"/")
	if err := cmd.Run(); err == nil {
		return nil
	} else {
		return fmt.Errorf("gio unmount: %w", err)
	}
}
