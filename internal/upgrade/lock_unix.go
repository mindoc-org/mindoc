//go:build unix

package upgrade

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// Flock the shared directory, not a file owned by the first installer.
// Opening the target for coordination does not authorize writes through links.
func publicationHandle(root *os.Root) (*os.File, error) {
	return os.OpenFile(filepath.Join(root.Name(), "runtime"), os.O_RDONLY|unix.O_DIRECTORY, 0)
}

func lockFile(file *os.File, exclusive, try bool) error {
	flags := unix.LOCK_SH
	if exclusive {
		flags = unix.LOCK_EX
	}
	if try {
		flags |= unix.LOCK_NB
	}
	return unix.Flock(int(file.Fd()), flags)
}
