package commands

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/beego/beego/v2/core/logs"
	"github.com/beego/beego/v2/server/web"
	"github.com/mindoc-org/mindoc/cache"
	"github.com/mindoc-org/mindoc/conf"
)

func TestCacheNamespacePerInstallation(t *testing.T) {
	orig := web.AppConfig.DefaultString("app_key", "")
	defer web.AppConfig.Set("app_key", orig)
	web.AppConfig.Set("app_key", "site-A")
	a := cacheNamespace()
	web.AppConfig.Set("app_key", "site-B")
	if cacheNamespace() == a {
		t.Fatal("two sites with identical database paths share cache")
	}
	web.AppConfig.Set("app_key", "site-A")
	if cacheNamespace() != a {
		t.Fatal("cache identity changed")
	}
}

func TestStaticAliases(t *testing.T) {
	dir := t.TempDir()
	static := filepath.Join(dir, "static")
	snapshot := filepath.Join(dir, "verified")
	other := filepath.Join(dir, "static-other")
	routes := map[string]string{"/assets": static, "/scripts": filepath.Join(static, "js"), "/custom": other}
	if err := mapStaticAliases(routes, static, snapshot); err != nil {
		t.Fatal(err)
	}
	if routes["/assets"] != snapshot || routes["/scripts"] != filepath.Join(snapshot, "js") || routes["/custom"] != other {
		t.Fatal(routes)
	}
	old := web.BConfig.WebConfig.StaticDir
	defer func() { web.BConfig.WebConfig.StaticDir = old }()
	routes["/assets/js"] = routes["/scripts"]
	web.BConfig.WebConfig.StaticDir = routes
	if err := os.MkdirAll(routes["/scripts"], 0755); err != nil {
		t.Fatal(err)
	}
	for name, build := range map[string]func(string, ...string) string{"main.js": conf.URLForWithCdnJs, "main.css": conf.URLForWithCdnCss} {
		path := filepath.Join(routes["/scripts"], name)
		if err := os.WriteFile(path, []byte("current"), 0600); err != nil {
			t.Fatal(err)
		}
		for _, prefix := range []string{"/assets/js/", "/scripts/"} {
			stat, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if got := build(prefix+name, "version"); !strings.HasSuffix(got, prefix+name+"?v="+stat.ModTime().Format("20060102150405")) {
				t.Error(got)
			}
		}
	}
}

func TestLinkedStaticAlias(t *testing.T) {
	dir := t.TempDir()
	static, alias := filepath.Join(dir, "static"), filepath.Join(dir, "theme-assets")
	if err := os.MkdirAll(filepath.Join(static, "js"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(static, "js"), alias); err != nil {
		t.Skip(err)
	}
	routes := map[string]string{"/theme": alias, "/external": dir}
	if err := mapStaticAliases(routes, static, "verified"); err != nil {
		t.Fatal(err)
	}
	if routes["/theme"] != filepath.Join("verified", "js") || routes["/external"] != dir {
		t.Fatal(routes)
	}
}

func TestWatcherDuringRequests(t *testing.T) {
	// The watcher and the global logger both live until process exit.
	if os.Getenv("MINDOC_TEST_WATCHER") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestWatcherDuringRequests$", "-test.timeout=30s")
		cmd.Dir = t.TempDir()
		cmd.Env = append(os.Environ(), "MINDOC_TEST_WATCHER=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	// The parent owns this temporary directory. Windows cannot remove the
	// watched file or log while the child still holds their handles.
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	conf.ConfigurationFile = filepath.Join(dir, "app.conf")
	conf.AutoLoadDelay = 1
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(conf.ConfigurationFile, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("db_prefix=TeSt_\ndb_adapter=postgres\nsite=initial\n")
	if err := conf.LoadSiteConfig(conf.ConfigurationFile); err != nil {
		t.Fatal(err)
	}
	RegisterLogger(dir)
	// An invalid Redis change must leave the active backend usable.
	if err := conf.ReloadSiteConfig([]byte("cache=true\ncache_provider=memory\n")); err != nil {
		t.Fatal(err)
	}
	RegisterCache()
	if err := cache.Put("qa", "available", time.Minute); err != nil {
		t.Fatal(err)
	}
	originalNamespace := cacheNamespace()
	for _, db := range []string{"-1", "bad", "0"} {
		if err := conf.ReloadSiteConfig([]byte("db_prefix=other_\ncache=true\ncache_provider=redis\ncache_redis_host=127.0.0.1:0\ncache_redis_db=" + db + "\n")); err != nil {
			t.Fatal(err)
		}
		RegisterCache()
		var got string
		if cacheNamespace() != originalNamespace || cache.Get("qa", &got) != nil || got != "available" {
			t.Fatal("failed cache change affected live site")
		}
	}
	RegisterAutoLoadConfig()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logs.Info("reading site settings")
		fmt.Fprintf(w, "%s/%s", conf.GetDatabasePrefix(), web.AppConfig.DefaultString("db_adapter", ""))
	}))
	defer srv.Close()
	var wg sync.WaitGroup
	stop := make(chan struct{})
	defer func() { close(stop); wg.Wait() }()
	for range 3 {
		wg.Go(func() {
			for {
				res, err := srv.Client().Get(srv.URL)
				if err != nil {
					t.Error(err)
					return
				}
				body, err := io.ReadAll(res.Body)
				res.Body.Close()
				if err != nil || string(body) != "TeSt_/postgres" {
					t.Error(string(body), err)
					return
				}
				select {
				case <-stop:
					return
				case <-time.After(2 * time.Millisecond):
				}
			}
		})
	}
	for i := 1; i <= 6; i++ {
		write(fmt.Sprintf("site=%d\ndb_prefix=other_\ndb_adapter=mysql\nlog_level=Warning\n", i))
		deadline := time.Now().Add(3 * time.Second)
		for web.AppConfig.DefaultInt("site", 0) != i {
			if time.Now().After(deadline) {
				t.Fatal("watcher did not apply site setting", i)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}
