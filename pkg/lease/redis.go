package lease

import (
	"context"
	"time"

	"gateway/pkg/cache/redis"
)

// redisBackend 把租约放在已有的 Redis 连接上。
// 抢占用 SET NX，续期和释放用比较 token 的脚本，避免延长或删掉别人的租约。
type redisBackend struct {
	cache *redis.RedisCache
}

// TryAcquire 键不存在时写入 token。已是同一 token 则续期，其它 token 持有时返回 false。
func (b *redisBackend) TryAcquire(ctx context.Context, key, token string, ttl time.Duration) (bool, error) {
	if err := validate(key, ttl); err != nil {
		return false, err
	}
	if token == "" {
		return false, errEmptyToken
	}
	storeKey := storageKey(key)
	ok, err := b.cache.SetNX(ctx, storeKey, []byte(token), ttl)
	if err != nil || ok {
		return ok, err
	}
	return b.cache.CompareExpire(ctx, storeKey, []byte(token), ttl)
}

// Renew 仅当 token 仍匹配时延长有效期。键已过期或被别人持有时返回 false。
func (b *redisBackend) Renew(ctx context.Context, key, token string, ttl time.Duration) (bool, error) {
	if err := validate(key, ttl); err != nil {
		return false, err
	}
	if token == "" {
		return false, errEmptyToken
	}
	return b.cache.CompareExpire(ctx, storageKey(key), []byte(token), ttl)
}

// Release 仅当 token 仍匹配时删除键。
func (b *redisBackend) Release(ctx context.Context, key, token string) error {
	if token == "" {
		return nil
	}
	if err := validate(key, minTTL); err != nil {
		return nil
	}
	_, err := b.cache.CompareDelete(ctx, storageKey(key), []byte(token))
	return err
}

// Value 读取未过期的租约值。键不存在时 ok 为 false。
func (b *redisBackend) Value(ctx context.Context, key string) (string, bool, error) {
	if err := validateKey(key); err != nil {
		return "", false, err
	}
	raw, err := b.cache.GetString(ctx, storageKey(key))
	if err != nil || raw == "" {
		return "", false, err
	}
	return raw, true, nil
}
