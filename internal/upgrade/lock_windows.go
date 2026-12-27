package upgrade

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func publicationHandle(root *os.Root) (*os.File, error) {
	// Coordinate on the actual runtime volume, including junctions. Only
	// this empty lock lives there. Archive and snapshot writes use privateDir.
	dir, err := os.OpenRoot(filepath.Join(root.Name(), "runtime"))
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	const name = ".mindoc-upgrade.lock"
	// O_CREATE requests write access even for an existing Windows file.
	f, err := dir.Open(name)
	if os.IsNotExist(err) {
		f, err = dir.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_RDONLY, 0600)
		if os.IsExist(err) {
			return dir.Open(name)
		}
	}
	return f, err
}

func lockFile(file *os.File, exclusive, try bool) error {
	var flags uint32
	if exclusive {
		flags = windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	if try {
		flags |= windows.LOCKFILE_FAIL_IMMEDIATELY
	}
	return windows.LockFileEx(windows.Handle(file.Fd()), flags, 0, 1, 0, &windows.Overlapped{})
}
