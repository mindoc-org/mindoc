package upgrade

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"testing/fstest"
	"time"
)

func fixture(t *testing.T) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}

func put(t *testing.T, r *os.Root, name, data string) {
	t.Helper()
	if err := r.MkdirAll(path.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := r.WriteFile(name, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func expect(t *testing.T, root *os.Root, name, want string) {
	t.Helper()
	data, err := root.ReadFile(name)
	if err != nil || string(data) != want {
		t.Fatalf("%s: got %q, %v", name, data, err)
	}
}

func TestUpgradeStockOnly(t *testing.T) {
	root := fixture(t)
	put(t, root, "conf/app.conf", "custom db")
	put(t, root, "static/editor.js", "stock\r\n")
	put(t, root, "static/theme.css", "custom theme")
	put(t, root, "views/custom.tpl", "custom template")
	put(t, root, "conf/lang/zh-cn.ini", "custom language")
	stock := map[string][]string{"static/editor.js": {digest([]byte("stock\n"))}}
	src := fstest.MapFS{
		"conf/app.conf":       {Data: []byte("default")},
		"static/editor.js":    {Data: []byte("new js")},
		"static/theme.css":    {Data: []byte("new css")},
		"views/new.tpl":       {Data: []byte("new template")},
		"conf/lang/zh-cn.ini": {Data: []byte("new language")},
	}
	for i := 0; i < 2; i++ {
		if err := syncAssets(root, src, stock, map[string][]byte{}); err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]string{
			"conf/app.conf": "custom db", "static/editor.js": "new js",
			"static/theme.css": "custom theme", "views/custom.tpl": "custom template",
			"views/new.tpl": "new template", "conf/lang/zh-cn.ini": "custom language",
			"runtime/upgrade/incoming/static/theme.css":    "new css",
			"runtime/upgrade/incoming/conf/lang/zh-cn.ini": "new language",
		} {
			expect(t, root, name, want)
		}
		const stamp = 1700000000
		info, err := root.Stat("static/editor.js")
		if err != nil {
			t.Fatal(err)
		}
		if i == 1 && info.ModTime().Unix() != stamp {
			t.Fatal("unchanged file rewritten")
		}
		if err := root.Chtimes("static/editor.js", time.Unix(stamp, 0), time.Unix(stamp, 0)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestArchiveRetryAndIsolation(t *testing.T) {
	r := fixture(t)
	const old = "uploads/books/23/book.zip"
	put(t, r, old, "legacy")
	put(t, r, "uploads/books/23/attachment.zip", "untouched")
	put(t, r, "uploads/books/custom/book.zip", "untouched")
	put(t, r, "runtime/upgrade", "blocked")
	if err := archiveExports(r); err == nil {
		t.Fatal("expected backup failure")
	}
	expect(t, r, old, "legacy")
	if err := r.Remove("runtime/upgrade"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := archiveExports(r); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.Stat(old); !os.IsNotExist(err) {
		t.Fatal("legacy file still public")
	}
	dir, err := r.Open("runtime/upgrade/legacy-exports")
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	names, err := dir.Readdirnames(-1)
	if err != nil || len(names) != 1 {
		t.Fatalf("backup count: %v %v", names, err)
	}
	expect(t, r, "runtime/upgrade/legacy-exports/"+names[0], "legacy")
	expect(t, r, "uploads/books/23/attachment.zip", "untouched")
	expect(t, r, "uploads/books/custom/book.zip", "untouched")
}

func TestRuntimeAssetSnapshot(t *testing.T) {
	root := fixture(t)
	put(t, root, "static/js/main.js", "old")
	put(t, root, "static/extra.css", "theme")
	put(t, root, "conf/app.conf", "private")
	put(t, root, "views/current.tpl", "custom")
	pending := map[string][]byte{
		"static/js/main.js":    []byte("secure"),
		"static/new/new.js":    []byte("new"),
		"views/book/index.tpl": []byte("new form"),
		"conf/lang/zh-cn.ini":  []byte("current"),
	}
	type result struct {
		dirs map[string]string
		err  error
	}
	results := make(chan result, 4)
	for range 4 {
		go func() {
			dirs, err := runtimeAssets(root, pending)
			results <- result{dirs, err}
		}()
	}
	var dirs map[string]string
	for range 4 {
		r := <-results
		if r.err != nil {
			t.Error(r.err)
			continue
		}
		if dirs != nil && !maps.Equal(r.dirs, dirs) {
			t.Errorf("concurrent snapshot mismatch: %v and %v", dirs, r.dirs)
		}
		dirs = r.dirs
	}
	if t.Failed() {
		return
	}
	for group, files := range map[string]map[string]string{
		"static":    {"js/main.js": "secure", "extra.css": "theme", "new/new.js": "new"},
		"views":     {"current.tpl": "custom", "book/index.tpl": "new form"},
		"conf/lang": {"zh-cn.ini": "current"},
	} {
		dir, err := os.OpenRoot(dirs[group])
		if err != nil {
			t.Fatal(err)
		}
		for name, want := range files {
			expect(t, dir, name, want)
		}
		if _, err := dir.Stat("app.conf"); !os.IsNotExist(err) {
			t.Fatal("configuration copied into assets")
		}
		dir.Close()
	}
	expect(t, root, "static/js/main.js", "old")
	if err := root.Remove("static/extra.css"); err != nil {
		t.Fatal(err)
	}
	next, err := runtimeAssets(root, pending)
	if err != nil {
		t.Fatal(err)
	}
	if next["static"] == dirs["static"] || next["views"] != dirs["views"] {
		t.Fatal("snapshot does not reflect custom files")
	}
	if _, err := os.Stat(filepath.Join(next["static"], "extra.css")); !os.IsNotExist(err) {
		t.Fatal("removed custom file still public")
	}
	if err := os.WriteFile(filepath.Join(next["static"], "js/main.js"), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	repaired, err := runtimeAssets(root, pending)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(repaired["static"], "js/main.js"))
	if err != nil || string(data) != "secure" || repaired["static"] == next["static"] {
		t.Fatal("trusted corrupted runtime assets", err)
	}
	reused, err := runtimeAssets(root, pending)
	if err != nil || reused["static"] != repaired["static"] {
		t.Fatal("recovery was not stable", err)
	}
	if !readOnly(syscall.EROFS) || readOnly(syscall.ENOSPC) {
		t.Fatal("unrelated errors masked")
	}
}

func TestSnapshotLifetime(t *testing.T) {
	r := fixture(t)
	pending := map[string][]byte{"static/js/editor.js": []byte("current")}
	start := func() (string, *os.File) {
		dirs, lease, err := prepareRuntimeAssets(r, pending)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { lease.Close() })
		return dirs["static"], lease
	}
	put(t, r, "static/custom", "one")
	first, a := start()
	put(t, r, "static/custom", "two")
	second, b := start()
	if first == second {
		t.Fatal("served stale custom file")
	}
	if data, err := os.ReadFile(filepath.Join(first, "custom")); err != nil || string(data) != "one" {
		t.Fatal("removed active snapshot", err)
	}
	a.Close()
	b.Close()
	put(t, r, assetBase+"/user-backup/custom", "preserve")
	last, _ := start()
	if _, err := os.Stat(first); !os.IsNotExist(err) || last != second {
		t.Fatal("did not prune inactive tree", err)
	}
	expect(t, r, assetBase+"/user-backup/custom", "preserve")
}

func TestRecoverySurvivesCollection(t *testing.T) {
	r := fixture(t)
	start := func() string {
		dirs, lease, err := prepareRuntimeAssets(r, map[string][]byte{"static/editor.js": []byte("current")})
		if err != nil {
			t.Fatal(err)
		}
		defer lease.Close()
		file := filepath.Join(dirs["static"], "editor.js")
		if data, err := os.ReadFile(file); err != nil || string(data) != "current" {
			t.Fatal("invalid served script", err)
		}
		return file
	}
	first := start()
	if err := os.WriteFile(first, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	recovered := start()
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Fatal("old snapshot not collected", err)
	}
	for range 3 {
		if next := start(); next != recovered {
			t.Fatalf("recopied valid snapshot %s as %s", recovered, next)
		}
	}
}

// Check the lock at the actual source read, not only during publication.
type checkedAssets struct{ fstest.MapFS }

func (src checkedAssets) ReadFile(name string) ([]byte, error) {
	root, err := os.OpenRoot(".")
	if err != nil {
		return nil, err
	}
	defer root.Close()
	file, err := publicationHandle(root)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if lockFile(file, true, true) == nil {
		return nil, fmt.Errorf("read %s outside publication lock", name)
	}
	return src.MapFS.ReadFile(name)
}

func TestReadOnlyParallelUpgrade(t *testing.T) {
	if os.Getenv("MINDOC_TEST_UPGRADE_CHILD") == "1" {
		Defaults = checkedAssets{fstest.MapFS{
			"static/js/main.js":    {Data: []byte("new")},
			"static/writable.js":   {Data: []byte("updated")},
			"views/book/index.tpl": {Data: []byte("new template")},
		}}
		dirs, lease, err := Prepare(".")
		if err != nil {
			t.Fatal(err)
		}
		if lease == nil || dirs["static"] == "" {
			t.Fatal("expected read-only fallback")
		}
		defer lease.Close()
		tree, err := os.OpenRoot(dirs["static"])
		if err != nil {
			t.Fatal(err)
		}
		defer tree.Close()
		expect(t, tree, "js/main.js", "new")
		expect(t, tree, "writable.js", "updated")
		return
	}
	r := fixture(t)
	old, err := os.ReadFile("../integration/testdata/v2.3.0-main.js.txt")
	if err != nil {
		t.Fatal(err)
	}
	put(t, r, "static/js/main.js", string(old))
	deny := "static/js"
	if runtime.GOOS == "windows" {
		deny += "/main.js"
	}
	if err := r.Chmod(deny, 0555); err != nil {
		t.Fatal(err)
	}
	defer r.Chmod(deny, 0755)
	if runtime.GOOS != "windows" {
		if err := r.WriteFile("static/js/probe", nil, 0600); err == nil {
			t.Skip("account bypasses read-only directory")
		}
		// A previous installer may own a private lock the service cannot open.
		put(t, r, "runtime/.mindoc-upgrade.lock", "previous installer")
		if err := r.Chmod("runtime/.mindoc-upgrade.lock", 0); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan error, 4)
	for range 4 {
		go func() {
			cmd := exec.Command(os.Args[0], "-test.run=^TestReadOnlyParallelUpgrade$")
			cmd.Dir = r.Name()
			cmd.Env = append(os.Environ(), "MINDOC_TEST_UPGRADE_CHILD=1")
			out, err := cmd.CombinedOutput()
			if err != nil {
				err = fmt.Errorf("%w: %s", err, out)
			}
			done <- err
		}()
	}
	for range 4 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	expect(t, r, "static/js/main.js", string(old))
	expect(t, r, "static/writable.js", "updated")
	expect(t, r, "views/book/index.tpl", "new template")
}

func TestReadOnlyStockUpgrade(t *testing.T) {
	root := fixture(t)
	put(t, root, "views/book/index.tpl", "old")
	put(t, root, "views/book/custom.tpl", "custom")
	put(t, root, "conf/app.conf", "live config")
	deny := "views/book"
	if runtime.GOOS == "windows" {
		deny += "/index.tpl"
	}
	if err := root.Chmod(deny, 0444); err != nil {
		t.Fatal(err)
	}
	defer root.Chmod(deny, 0755)
	if runtime.GOOS != "windows" {
		if err := root.Chmod(deny, 0555); err != nil {
			t.Fatal(err)
		}
		if err := root.WriteFile("views/book/writable", nil, 0600); err == nil {
			t.Skip("account bypasses directory permissions")
		}
	}
	src := fstest.MapFS{"views/book/index.tpl": {Data: []byte("new")}, "views/book/custom.tpl": {Data: []byte("default")}}
	known := map[string][]string{"views/book/index.tpl": {digest([]byte("old"))}}
	pending := map[string][]byte{}
	if err := syncAssets(root, src, known, pending); err != nil {
		t.Fatal(err)
	}
	dirs, err := runtimeAssets(root, pending)
	if err != nil {
		t.Fatal(err)
	}
	views, err := os.OpenRoot(dirs["views"])
	if err != nil {
		t.Fatal(err)
	}
	defer views.Close()
	expect(t, views, "book/index.tpl", "new")
	expect(t, views, "book/custom.tpl", "custom")
	expect(t, root, "views/book/index.tpl", "old")
	expect(t, root, "conf/app.conf", "live config")
	expect(t, root, "runtime/upgrade/incoming/views/book/custom.tpl", "default")
}

func TestSnapshotRejectsLinks(t *testing.T) {
	r := fixture(t)
	put(t, r, "static/asset", "old")
	put(t, r, "conf/app.conf", "secret")
	if err := r.Symlink("../conf/app.conf", "static/link"); err != nil {
		t.Skip(err)
	}
	if _, err := runtimeAssets(r, map[string][]byte{"static/asset": []byte("new")}); err == nil {
		t.Fatal("followed link while building static tree")
	}
}

func TestSnapshotMaterializesLocalLinks(t *testing.T) {
	r := fixture(t)
	put(t, r, "static/themes/local.css", "theme")
	if err := r.Symlink("themes/local.css", "static/style.css"); err != nil {
		t.Skip(err)
	}
	if err := r.Symlink("themes", "static/current"); err != nil {
		t.Skip(err)
	}
	if err := r.Symlink("style.css", "static/chain.css"); err != nil {
		t.Fatal(err)
	}
	put(t, r, "static/themes/extra", "custom")
	if err := r.Symlink("themes/extra", "static/custom.css"); err != nil {
		t.Fatal(err)
	}
	dirs, err := runtimeAssets(r, map[string][]byte{"static/themes/local.css": []byte("updated"), "static/themes/new.css": []byte("added")})
	if err != nil {
		t.Fatal(err)
	}
	group, err := os.OpenRoot(dirs["static"])
	if err != nil {
		t.Fatal(err)
	}
	defer group.Close()
	expect(t, group, "current/extra", "custom")
	expect(t, group, "custom.css", "custom")
	expect(t, group, "current/new.css", "added")
	for _, name := range []string{"style.css", "chain.css", "current/local.css"} {
		expect(t, group, name, "updated")
		if info, err := group.Lstat(name); err != nil || !info.Mode().IsRegular() {
			t.Fatal("link copied", name, err)
		}
	}
}

func TestSnapshotUsesDiskCasing(t *testing.T) {
	r := fixture(t)
	put(t, r, "static/Js/Main.js", "old")
	_, err := r.Stat("static/js/main.js")
	insensitive := err == nil
	dirs, err := runtimeAssets(r, map[string][]byte{"static/js/main.js": []byte("new"), "static/js/added.js": []byte("added")})
	if err != nil {
		t.Fatal(err)
	}
	tree, err := os.OpenRoot(dirs["static"])
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	expect(t, tree, "js/main.js", "new")
	expect(t, tree, "js/added.js", "added")
	if insensitive {
		expect(t, tree, "Js/Main.js", "new")
	} else {
		expect(t, tree, "Js/Main.js", "old")
	}
}

func TestArchiveOwnerChange(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix directory permissions")
	}
	r := fixture(t)
	put(t, r, "uploads/books/23/book.zip", "legacy")
	if err := archiveExports(r); err != nil {
		t.Fatal(err)
	}
	if err := r.Chmod("runtime/upgrade", 0); err != nil {
		t.Fatal(err)
	}
	defer r.Chmod("runtime/upgrade", 0700)
	if _, err := r.Stat(assetBase); !os.IsPermission(err) {
		t.Skip("process bypasses directory permissions")
	}
	original := Defaults
	t.Cleanup(func() { Defaults = original })
	Defaults = fstest.MapFS{"views/account/login.tpl": {Data: []byte("default")}}
	put(t, r, "views/account/login.tpl", "custom")
	for range 3 {
		if _, lease, err := Prepare(r.Name()); err != nil || lease != nil {
			t.Fatalf("optional cleanup blocked restart: %v", err)
		}
	}
	expect(t, r, "views/account/login.tpl", "custom")
	if _, _, err := prepareRuntimeAssets(r, map[string][]byte{"static/main.js": []byte("current")}); err == nil {
		t.Fatal("required snapshot silently skipped")
	}
}

func TestLinkedRuntimeUpgrade(t *testing.T) {
	r := fixture(t)
	original := Defaults
	t.Cleanup(func() { Defaults = original })
	if err := r.Mkdir("storage", 0700); err != nil {
		t.Fatal(err)
	}
	if err := r.Symlink("storage", "runtime"); err != nil {
		t.Skip(err)
	}
	put(t, r, "conf/app.conf", "active")
	put(t, r, "views/account/login.tpl", "custom")
	Defaults = fstest.MapFS{"static/main.js": {Data: []byte("current")}, "views/account/login.tpl": {Data: []byte("default")}, "conf/app.conf.example": {Data: []byte("sample")}}
	if runtime.GOOS != "windows" {
		if err := r.Chmod("conf", 0555); err != nil {
			t.Fatal(err)
		}
		defer r.Chmod("conf", 0755)
	}
	for range 3 {
		if _, lease, err := Prepare(r.Name()); err != nil || lease != nil {
			t.Fatal("optional sample requires private snapshot", err)
		}
	}
	expect(t, r, "conf/app.conf", "active")
	expect(t, r, "views/account/login.tpl", "custom")
	expect(t, r, "static/main.js", "current")
	if err := privateDir(r, "runtime/upgrade/legacy-exports"); err == nil {
		t.Fatal("private archives followed a link")
	}
}
