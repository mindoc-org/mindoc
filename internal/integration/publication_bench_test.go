package integration

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	beegoCache "github.com/beego/beego/v2/client/cache"
	"github.com/beego/beego/v2/client/orm"
	"github.com/mindoc-org/mindoc/cache"
	"github.com/mindoc-org/mindoc/conf"
	"github.com/mindoc-org/mindoc/models"
)

// Compare the previous best case (a warm in-process hit checked against
// the live release) with a single read of the public columns.
func BenchmarkPublishedRead(b *testing.B) {
	if err := orm.RegisterDataBase("default", "sqlite3", filepath.Join(b.TempDir(), "read.db")); err != nil {
		b.Fatal(err)
	}
	db, err := orm.GetDB()
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	orm.RegisterModelWithPrefix(conf.GetDatabasePrefix(), models.NewDocument())
	if err := orm.RunSyncdb("default", false, false); err != nil {
		b.Fatal(err)
	}
	cache.Init(beegoCache.NewMemoryCache())
	defer cache.Init(&cache.NullCache{})
	for _, size := range []int{1024, 65536} {
		row := models.Document{BookId: 1, Identify: fmt.Sprint("sample", size), Release: strings.Repeat("x", size), Version: 42}
		if _, err := orm.NewOrm().Insert(&row); err != nil {
			b.Fatal(err)
		}
		id := fmt.Sprint(row.DocumentId)
		key := "Document.Id." + id
		if err := cache.Put(key, row, time.Hour); err != nil {
			b.Fatal(err)
		}
		b.Run(fmt.Sprintf("%dKiB", size/1024), func(b *testing.B) {
			b.Run("validated-hit", func(b *testing.B) {
				for b.Loop() {
					var hit, live models.Document
					if err := cache.Get(key, &hit); err != nil {
						b.Fatal(err)
					}
					err := orm.NewOrm().QueryTable(&live).Filter("document_id", hit.DocumentId).One(&live, "book_id", "identify", "version", "release")
					if err != nil || hit.BookId != live.BookId || hit.Identify != live.Identify || hit.Version != live.Version || hit.Release != live.Release {
						b.Fatal("invalid cache", err)
					}
				}
			})
			b.Run("published-columns", func(b *testing.B) {
				for b.Loop() {
					doc, err := models.NewDocument().ReadPublished(row.BookId, id)
					if err != nil || doc.Release != row.Release {
						b.Fatal("wrong release", err)
					}
				}
			})
		})
	}
}
