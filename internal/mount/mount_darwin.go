package mount

import (
	"fmt"
	"os/exec"
)

func Mount(url, mountPoint string) (Result, error) {
	// open dav:// URL — Finder handles mounting (unprivileged)
	cmd := exec.Command("open", "dav://"+stripScheme(url)+"/")
	if err := cmd.Run(); err == nil {
		fmt.Printf("Opened Finder mount for dav://%s/\n", stripScheme(url))
		return Result{
			Status:  StatusExternal,
			Message: "Finder opened the WebDAV mount flow, but the configured mount_point was not verified",
		}, nil
	} else {
		fmt.Printf("Auto-mount failed. To mount manually:\n")
		fmt.Printf("  open dav://%s/\n", stripScheme(url))
		fmt.Printf("Or with mount_webdav (requires sudo):\n")
		fmt.Printf("  sudo mount_webdav %s %s\n", url, mountPoint)
		return Result{}, fmt.Errorf("open dav mount: %w", err)
	}
}

func Unmount(url, mountPoint string) error {
	cmd := exec.Command("umount", mountPoint)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("umount %s: %w", mountPoint, err)
	}
	return nil
}
