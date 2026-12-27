package upgrade

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func junction(t *testing.T, link, target string) {
	t.Helper()
	if out, err := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

func TestWindowsJunctions(t *testing.T) {
	r := fixture(t)
	external := t.TempDir()
	junction(t, filepath.Join(r.Name(), "runtime"), external)
	for range 3 {
		f, err := publicationHandle(r)
		if err != nil {
			t.Fatal(err)
		}
		if err := lockFile(f, true, false); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	if info, err := os.Stat(filepath.Join(external, ".mindoc-upgrade.lock")); err != nil || info.Size() != 0 {
		t.Fatal("missing runtime lock", err)
	}
	if _, err := r.Stat(".mindoc-upgrade.lock"); !os.IsNotExist(err) {
		t.Fatal("unexpected installation root lock", err)
	}
	if err := r.MkdirAll("uploads/books", 0700); err != nil {
		t.Fatal(err)
	}
	junction(t, filepath.Join(r.Name(), "uploads/books/23"), external)
	if err := os.WriteFile(filepath.Join(external, "book.zip"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := archiveExports(r); err == nil {
		t.Fatal("unverified legacy export remained publicly served")
	}
}

func TestReadOnlyPublicationLock(t *testing.T) {
	r := fixture(t)
	const name = "runtime/.mindoc-upgrade.lock"
	put(t, r, name, "")
	if err := r.Chmod(name, 0400); err != nil {
		t.Fatal(err)
	}
	defer r.Chmod(name, 0600)
	f, err := publicationHandle(r)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := lockFile(f, true, false); err != nil {
		t.Fatal(err)
	}
}
