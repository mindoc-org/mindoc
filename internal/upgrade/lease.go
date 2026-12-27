package upgrade

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
)

const assetBase = "runtime/upgrade/assets"

// The caller holds the publication lock from before the first source write
// through the handoff to the shared lifetime lock.
func prepareRuntimeAssets(root *os.Root, pending map[string][]byte) (map[string]string, *os.File, error) {
	if len(pending) == 0 {
		// A linked runtime can serve an ordinary writable installation. Never
		// collect or create private snapshots through that link.
		if info, err := root.Lstat("runtime"); err == nil && !info.IsDir() {
			return nil, nil, nil
		}
		if _, err := root.Lstat(assetBase); errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
			return nil, nil, nil
		}
	}
	if err := privateDir(root, assetBase); err != nil {
		return nil, nil, err
	}
	dirs, err := runtimeAssets(root, pending)
	if err != nil {
		return nil, nil, err
	}
	openLease := func() (*os.File, error) { return root.OpenFile(assetBase+"/.active", os.O_CREATE|os.O_RDWR, 0600) }
	active, err := openLease()
	if len(pending) == 0 && readOnly(err) {
		// A previous installer owns the private snapshots. Nothing here
		// needs a lease unless we actually serve a snapshot.
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	exclusive := lockFile(active, true, true) == nil
	if exclusive {
		pruneSnapshots(root, dirs)
	}
	if len(pending) == 0 {
		active.Close()
		return nil, nil, nil
	}
	if exclusive {
		// Closing releases the exclusive lock. The publish lock prevents
		// a second collector from entering before we acquire the shared one.
		active.Close()
		active, err = openLease()
		if err != nil {
			return nil, nil, err
		}
	}
	if err := lockFile(active, false, false); err != nil {
		active.Close()
		return nil, nil, err
	}
	return dirs, active, nil
}

var generatedTree = regexp.MustCompile(`^((static|views|lib|conf-lang)-[0-9a-f]{64}(-[1-9][0-9]*)?|\.stage-[A-Z2-7]{26})$`)

func pruneSnapshots(root *os.Root, dirs map[string]string) {
	keep := make(map[string]bool)
	for _, dir := range dirs {
		keep[filepath.Base(dir)] = true
	}
	entries, err := fs.ReadDir(root.FS(), assetBase)
	if err != nil {
		log.Printf("读取历史资源副本失败: %v", err)
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || keep[entry.Name()] || !generatedTree.MatchString(entry.Name()) {
			continue
		}
		if err := root.RemoveAll(path.Join(assetBase, entry.Name())); err != nil {
			log.Printf("清理历史资源副本失败: %v", err)
		}
	}
}
