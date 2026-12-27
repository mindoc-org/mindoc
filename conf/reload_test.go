package conf

import (
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"github.com/beego/beego/v2/server/web"
)

func TestReloadKeepsRunningAssets(t *testing.T) {
	origFile, origApp, origINI := ConfigurationFile, web.AppConfig, siteConfig.live
	orig := *web.BConfig
	t.Cleanup(func() {
		ConfigurationFile, web.AppConfig, siteConfig.live = origFile, origApp, origINI
		*web.BConfig = orig
	})
	ConfigurationFile = filepath.Join(t.TempDir(), "app.conf")
	const old = "StaticDir=static:static uploads:uploads\nViewsPath=views\nrunmode=prod\nold=value\n"
	const updated = "StaticDir=static:static uploads:uploads\nViewsPath=views\nrunmode=prod\nsite=updated\n[prod]\nsite=live\n"
	if err := os.WriteFile(ConfigurationFile, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BEEGO_RUNMODE", "prod")
	if err := LoadSiteConfig(ConfigurationFile); err != nil {
		t.Fatal(err)
	}
	if err := web.AppConfig.Set("i18n_map", "translations"); err != nil {
		t.Fatal(err)
	}
	w := &web.BConfig.WebConfig
	w.StaticDir["/static"] = "verified/static"
	w.ViewsPath = "verified/views"
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 100 {
				if w.StaticDir["/static"] != "verified/static" || w.ViewsPath != "verified/views" || web.AppConfig.DefaultString("i18n_map", "") != "translations" {
					t.Error("live resources changed during reload")
					return
				}
			}
		})
	}
	for range 4 {
		wg.Go(func() {
			for _, body := range [][]byte{[]byte(updated), nil} {
				if err := ReloadSiteConfig(body); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	if web.AppConfig.DefaultString("site", "") != "live" || web.AppConfig.DefaultString("old", "") != "" {
		t.Fatal("site settings were not reloaded")
	}
	if err := ReloadSiteConfig([]byte("bad line")); err == nil {
		t.Fatal("accepted malformed config")
	}
	if data, err := os.ReadFile(ConfigurationFile); err != nil || string(data) != updated {
		t.Fatal("invalid update replaced saved settings")
	}
}

func TestReloadValidatesBeforePublishing(t *testing.T) {
	origFile, origApp, origINI := ConfigurationFile, web.AppConfig, siteConfig.live
	orig := *web.BConfig
	t.Cleanup(func() {
		ConfigurationFile, web.AppConfig, siteConfig.live = origFile, origApp, origINI
		*web.BConfig = orig
	})
	t.Setenv("BEEGO_RUNMODE", "prod")
	ConfigurationFile = filepath.Join(t.TempDir(), "app.conf")
	for _, enabled := range []bool{false, true} {
		initial := "site=original\ndb_prefix=TeSt_\ndb_adapter=postgres\nenablexsrf=" + strconv.FormatBool(enabled) + "\n"
		if err := os.WriteFile(ConfigurationFile, []byte(initial), 0600); err != nil {
			t.Fatal(err)
		}
		if err := LoadSiteConfig(ConfigurationFile); err != nil {
			t.Fatal(err)
		}
		for _, invalid := range []string{"[listen]\nHTTPPort=oops", "LogOutputs=missing,{}", "[prod]\nLogOutputs=missing,{}", "LogOutputs=console,{broken", "LogOutputs=file,{}",
			`LogOutputs=file,{"filename":"test.log","perm":"08"}`,
			"[prod]\n" + `LogOutputs=multifile,{"filename":"test.log","dirperm":"0899"}`,
			`LogOutputs=file,{"filename":"test.log","rotateperm":"invalid"}`,
		} {
			if err := os.WriteFile(ConfigurationFile, []byte(initial), 0600); err != nil {
				t.Fatal(err)
			}
			bad := []byte("site=invalid\n" + invalid + "\n")
			if err := ReloadSiteConfig(bad); err == nil {
				t.Errorf("accepted invalid framework settings %s", invalid)
			}
			if b, err := os.ReadFile(ConfigurationFile); err != nil || string(b) != initial {
				t.Error("invalid settings written to disk")
			}
			if err := os.WriteFile(ConfigurationFile, bad, 0600); err != nil {
				t.Fatal(err)
			}
			if err := ReloadSiteConfig(nil); err == nil || web.AppConfig.DefaultString("site", "") != "original" {
				t.Error("watcher published invalid configuration")
			}
		}
		switched := []byte("runmode=dev\n[dev]\nLogOutputs=missing,{}\n")
		t.Setenv("BEEGO_RUNMODE", "")
		if err := ReloadSiteConfig(switched); err == nil {
			t.Error("accepted invalid logging in next run mode")
		}
		t.Setenv("BEEGO_RUNMODE", "prod")
		if err := ReloadSiteConfig(switched); err != nil {
			t.Fatal("ignored environment override", err)
		}
		update := "site=updated\nLogOutputs=console,{}\n[prod]\ndb_adapter=mysql\nenablexsrf=" + strconv.FormatBool(!enabled) + "\n"
		if err := ReloadSiteConfig([]byte(update)); err != nil {
			t.Fatal(err)
		}
		if err := ReloadSiteConfig(nil); err != nil {
			t.Fatal(err)
		}
		if web.AppConfig.DefaultString("site", "") != "updated" || web.BConfig.WebConfig.EnableXSRF != enabled || web.AppConfig.DefaultBool("enablexsrf", true) != enabled {
			t.Error("XSRF diverged on reload", enabled)
		}
		if GetDatabasePrefix() != "TeSt_" || web.AppConfig.DefaultString("db_adapter", "") != "postgres" {
			t.Error("running database identity changed")
		}
		if err := LoadSiteConfig(ConfigurationFile); err != nil {
			t.Fatal(err)
		}
		if web.BConfig.WebConfig.EnableXSRF == enabled || web.AppConfig.DefaultBool("enablexsrf", true) == enabled {
			t.Fatal("XSRF did not apply after restart")
		}
		if GetDatabasePrefix() != "md_" || web.AppConfig.DefaultString("db_adapter", "") != "mysql" {
			t.Fatal("database settings did not apply on restart")
		}
	}
}
