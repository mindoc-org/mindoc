package upgrade

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"testing/fstest"

	"golang.org/x/sys/unix"
)

func TestReadOnlyFileMount(t *testing.T) {
	// Keep mounts on a private thread. Exiting the test goroutine with the
	// thread locked discards its namespace instead of returning it to Go.
	runtime.LockOSThread()
	if err := unix.Unshare(unix.CLONE_NEWNS); err != nil {
		if errors.Is(err, unix.EPERM) {
			t.Skip("requires a private mount namespace")
		}
		t.Fatal(err)
	}
	if err := unix.Mount("", "/", "", unix.MS_PRIVATE|unix.MS_REC, ""); err != nil {
		t.Fatal(err)
	}
	root := fixture(t)
	const name = "static/js/main.js"
	put(t, root, "original", "old")
	put(t, root, name, "underlying")
	dst := filepath.Join(root.Name(), name)
	if err := unix.Mount(filepath.Join(root.Name(), "original"), dst, "", unix.MS_BIND, ""); err != nil {
		t.Fatal(err)
	}
	defer unix.Unmount(dst, unix.MNT_DETACH)
	if err := unix.Mount("", dst, "", unix.MS_BIND|unix.MS_REMOUNT|unix.MS_RDONLY, ""); err != nil {
		t.Fatal(err)
	}
	pending := map[string][]byte{}
	src := fstest.MapFS{name: {Data: []byte("current")}}
	if err := syncAssets(root, src, map[string][]string{name: {digest([]byte("old"))}}, pending); err != nil {
		t.Fatal(err)
	}
	dirs, lease, err := prepareRuntimeAssets(root, pending)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	data, err := os.ReadFile(filepath.Join(dirs["static"], "js/main.js"))
	if err != nil || string(data) != "current" {
		t.Fatal("did not serve updated asset", err)
	}
	expect(t, root, name, "old")
}
