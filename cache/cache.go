package cache

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/beego/beego/v2/client/cache"
	"github.com/beego/beego/v2/core/logs"
)

type store struct {
	cache.Cache
	prefix string
}

var bm = store{Cache: &NullCache{}}
var cacheMu sync.RWMutex

func current() store {
	cacheMu.RLock()
	defer cacheMu.RUnlock()
	return bm
}

var nilctx = context.TODO()

func Get(key string, e interface{}) error {

	c := current()
	val, err := c.Get(nilctx, c.prefix+key)

	if err != nil {
		return errors.New("get cache error:" + err.Error())
	}

	if val == nil {
		return errors.New("cache does not exist")
	}
	if b, ok := val.([]byte); ok {
		buf := bytes.NewBuffer(b)

		decoder := gob.NewDecoder(buf)

		err := decoder.Decode(e)

		if err != nil {
			logs.Error("反序列化对象失败 ->", err)
		}
		return err
	} else if s, ok := val.(string); ok && s != "" {

		buf := bytes.NewBufferString(s)

		decoder := gob.NewDecoder(buf)

		err := decoder.Decode(e)

		if err != nil {
			logs.Error("反序列化对象失败 ->", err)
		}
		return err
	}
	return errors.New("value is not []byte or string")
}

func Put(key string, val interface{}, timeout time.Duration) error {

	var buf bytes.Buffer

	encoder := gob.NewEncoder(&buf)

	err := encoder.Encode(val)
	if err != nil {
		logs.Error("序列化对象失败 ->", err)
		return err
	}

	c := current()
	return c.Put(nilctx, c.prefix+key, buf.String(), timeout)
}

func Delete(key string) error {
	c := current()
	return c.Delete(nilctx, c.prefix+key)
}
func Incr(key string) error {
	c := current()
	return c.Incr(nilctx, c.prefix+key)
}
func Decr(key string) error {
	c := current()
	return c.Decr(nilctx, c.prefix+key)
}
func IsExist(key string) (bool, error) {
	c := current()
	return c.IsExist(nilctx, c.prefix+key)
}
func ClearAll() error {
	c := current()
	if c.prefix != "" {
		return errors.New("不能清空共享缓存")
	}
	return c.ClearAll(nilctx)
}

func StartAndGC(config string) error {
	return current().StartAndGC(config)
}

// Namespace identifies a database and table prefix without exposing details in keys.
func Namespace(identity ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(identity, "\x00")))
	return hex.EncodeToString(sum[:16]) + ":"
}

func Init(c cache.Cache) {
	InitSite(c, "")
}

// Publish the backend and its namespace together on reload.
func InitSite(c cache.Cache, prefix string) {
	cacheMu.Lock()
	old := bm
	bm = store{Cache: c, prefix: prefix}
	cacheMu.Unlock()
	if client, ok := old.Cache.(*redisCache); ok && client != c {
		_ = client.Close()
	}
}
