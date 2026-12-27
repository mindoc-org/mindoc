package controllers

import (
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"github.com/beego/beego/v2/client/orm"
	"github.com/beego/beego/v2/server/web"
	"github.com/beego/beego/v2/server/web/context"
	_ "github.com/mattn/go-sqlite3"
	"github.com/mindoc-org/mindoc/conf"
	"github.com/mindoc-org/mindoc/models"
)

func TestParallelRequestOrigins(t *testing.T) {
	if err := orm.RegisterDataBase("default", "sqlite3", filepath.Join(t.TempDir(), "options.db")); err != nil {
		t.Fatal(err)
	}
	db, err := orm.GetDB()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	orm.RegisterModelWithPrefix(conf.GetDatabasePrefix(), models.NewOption())
	if err := orm.RunSyncdb("default", false, false); err != nil {
		t.Fatal(err)
	}
	defer web.AppConfig.Set("baseurl", web.AppConfig.DefaultString("baseurl", ""))
	web.AppConfig.Set("baseurl", "")
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			want := fmt.Sprintf("https://site%d.example", i)
			for range 12 {
				ctx := context.NewContext()
				ctx.Reset(httptest.NewRecorder(), httptest.NewRequest("GET", want+"/", nil))
				ctx.Input.SetData("currentMember", (*models.Member)(nil))
				c := new(BaseController)
				c.Init(ctx, "HomeController", "Index", c)
				c.Prepare()
				if got := c.Data["BaseUrl"]; got != want || conf.SiteURL() != "" {
					t.Errorf("request %s got %v", want, got)
					return
				}
			}
		})
	}
	wg.Wait()
}
