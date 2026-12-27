package cache

import (
	"os"
	"sync"
	"testing"
	"time"

	beegoCache "github.com/beego/beego/v2/client/cache"
)

func TestSiteIsolation(t *testing.T) {
	original := current()
	defer InitSite(original.Cache, original.prefix)
	c := beegoCache.NewMemoryCache()
	a, b, d := Namespace("mysql", "site", "md_"), Namespace("mysql", "site", "TeSt_"), Namespace("mysql", "other", "md_")
	for _, key := range []string{"Document.Id.1", "Document.BookId.1.Identify.home", "blog-id-1"} {
		InitSite(c, a)
		if err := Put(key, "private", time.Hour); err != nil {
			t.Fatal(err)
		}
		var got string
		for _, prefix := range []string{b, d} {
			InitSite(c, prefix)
			if Get(key, &got) == nil {
				t.Fatal("shared cache returned another site's content")
			}
			if err := Delete(key); err != nil {
				t.Fatal(err)
			}
		}
		InitSite(c, a)
		if Get(key, &got) != nil || got != "private" {
			t.Fatal("another site deleted cached content")
		}
	}
}

func TestRedisCache(t *testing.T) {
	addr := os.Getenv("MINDOC_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("requires an isolated Redis instance with authentication")
	}
	original := current()
	defer InitSite(original.Cache, original.prefix)
	password := os.Getenv("MINDOC_TEST_REDIS_PASSWORD")
	if err := InitRedis(addr, password, 3, "qa:"+Namespace("redis", "a")); err != nil {
		t.Fatal(err)
	}
	const key = "Document.Id.1"
	if err := Put(key, "published", time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := InitRedis(addr, password+"wrong", 3, "qa:"); err == nil {
		t.Fatal("accepted invalid password")
	}
	var got string
	if err := Get(key, &got); err != nil || got != "published" {
		t.Fatal("failed reload discarded working cache", err)
	}
	if err := InitRedis(addr, password, 4, "qa:"+Namespace("redis", "a")); err != nil {
		t.Fatal(err)
	}
	if Get(key, &got) == nil {
		t.Fatal("ignored database selection")
	}
	if err := InitRedis(addr, password, 3, "qa:"+Namespace("redis", "a")); err != nil {
		t.Fatal(err)
	}
	if err := Delete(key); err != nil || Get(key, &got) == nil {
		t.Fatal("delete failed", err)
	}
}

func TestConcurrentReload(t *testing.T) {
	original := current()
	defer InitSite(original.Cache, original.prefix)
	stores := []beegoCache.Cache{beegoCache.NewMemoryCache(), beegoCache.NewMemoryCache()}
	prefixes := []string{Namespace("a"), Namespace("b")}
	// Plant a conflicting value under each other site's namespace.
	for i, c := range stores {
		InitSite(c, prefixes[1-i])
		if err := Put("doc", "foreign", time.Hour); err != nil {
			t.Fatal(err)
		}
		InitSite(c, prefixes[i])
		if err := Put("doc", "local", time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Go(func() {
			for range 100 {
				InitSite(stores[i%2], prefixes[i%2])
				var value string
				if err := Get("doc", &value); err != nil || value != "local" {
					t.Errorf("cache and namespace split: %q %v", value, err)
					return
				}
				_ = Put("scratch", "draft", time.Minute)
				_ = Delete("scratch")
			}
		})
	}
	wg.Wait()
}
