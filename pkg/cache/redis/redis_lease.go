package redis

import (
	"context"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// 续期和释放都先比较持有者，避免把别的节点刚抢到的租约延长或删掉。
const compareExpireScript = `
if redis.call("GET", KEYS[1]) == ARGV[1] then
	return redis.call("PEXPIRE", KEYS[1], ARGV[2])
end
return 0
`

const compareDeleteScript = `
if redis.call("GET", KEYS[1]) == ARGV[1] then
	return redis.call("DEL", KEYS[1])
end
return 0
`

var (
	compareExpireCmd = goredis.NewScript(compareExpireScript)
	compareDeleteCmd = goredis.NewScript(compareDeleteScript)
)

// CompareExpire 仅当键的当前值等于 expect 时，把过期时间改成 expiration。
// 值不匹配或键已不存在时返回 false，不改写该键。
func (r *RedisCache) CompareExpire(ctx context.Context, key string, expect []byte, expiration time.Duration) (bool, error) {
	if key == "" {
		return false, fmt.Errorf("缓存键不能为空")
	}
	if len(expect) == 0 {
		return false, fmt.Errorf("比较值不能为空")
	}
	if expiration <= 0 {
		return false, fmt.Errorf("过期时间必须大于0")
	}

	client, err := r.getUniversalClient()
	if err != nil {
		return false, err
	}

	ms := expiration.Milliseconds()
	if ms < 1 {
		ms = 1
	}
	n, err := compareExpireCmd.Run(ctx, client, []string{r.buildKey(key)}, string(expect), ms).Int()
	if err != nil {
		return false, fmt.Errorf("redis compare expire error: %w", err)
	}
	return n > 0, nil
}

// CompareDelete 仅当键的当前值等于 expect 时删除该键。
// 值不匹配或键已不存在时返回 false。
func (r *RedisCache) CompareDelete(ctx context.Context, key string, expect []byte) (bool, error) {
	if key == "" {
		return false, fmt.Errorf("缓存键不能为空")
	}
	if len(expect) == 0 {
		return false, fmt.Errorf("比较值不能为空")
	}

	client, err := r.getUniversalClient()
	if err != nil {
		return false, err
	}

	n, err := compareDeleteCmd.Run(ctx, client, []string{r.buildKey(key)}, string(expect)).Int()
	if err != nil {
		return false, fmt.Errorf("redis compare delete error: %w", err)
	}
	return n > 0, nil
}
