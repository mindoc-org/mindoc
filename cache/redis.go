package cache

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

// Use the same client as Redis sessions. Passing Password separately supports
// punctuation in credentials and keeps secrets out of connection errors.
type redisCache struct{ *redis.Client }

func InitRedis(addr, password string, db int, prefix string) error {
	c := &redisCache{redis.NewClient(&redis.Options{
		Addr: addr, Password: password, DB: db, MaxRetries: -1,
		DialTimeout: 2 * time.Second, ReadTimeout: 2 * time.Second, WriteTimeout: 2 * time.Second,
	})}
	if err := c.Ping(context.Background()).Err(); err != nil {
		_ = c.Close()
		return errors.New("Redis 连接或认证失败，请检查地址、密码和数据库编号")
	}
	InitSite(c, prefix)
	return nil
}

func (c *redisCache) Get(ctx context.Context, key string) (any, error) {
	v, err := c.Client.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	return v, err
}
func (c *redisCache) GetMulti(ctx context.Context, keys []string) ([]any, error) {
	return c.MGet(ctx, keys...).Result()
}
func (c *redisCache) Put(ctx context.Context, key string, value any, ttl time.Duration) error {
	return c.Set(ctx, key, value, ttl).Err()
}
func (c *redisCache) Delete(ctx context.Context, key string) error { return c.Del(ctx, key).Err() }
func (c *redisCache) Incr(ctx context.Context, key string) error {
	return c.Client.Incr(ctx, key).Err()
}
func (c *redisCache) Decr(ctx context.Context, key string) error {
	return c.Client.Decr(ctx, key).Err()
}
func (c *redisCache) IsExist(ctx context.Context, key string) (bool, error) {
	n, err := c.Exists(ctx, key).Result()
	return n > 0, err
}
func (c *redisCache) ClearAll(context.Context) error { return errors.ErrUnsupported }
func (c *redisCache) StartAndGC(string) error        { return errors.ErrUnsupported }
