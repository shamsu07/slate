package mount

import (
	"fmt"
	"os/exec"
)

func Mount(url, mountPoint string) error {
	// Try net use with drive letter S:
	cmd := exec.Command("net", "use", "S:", url)
	if err := cmd.Run(); err == nil {
		fmt.Println("Mounted WebDAV as S:")
		return nil
	} else {
		fmt.Printf("Auto-mount failed. To mount manually:\n")
		fmt.Printf("  net use S: %s\n", url)
		fmt.Printf("Or map a network drive in File Explorer to: %s\n", url)
		return fmt.Errorf("net use mount: %w", err)
	}
}

func Unmount(url, mountPoint string) error {
	cmd := exec.Command("net", "use", "S:", "/delete", "/y")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("net use delete: %w", err)
	}
	return nil
}
