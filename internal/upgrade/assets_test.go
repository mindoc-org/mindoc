package upgrade

import (
	"os"
	"path"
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
		if err := syncAssets(root, src, stock); err != nil {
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
