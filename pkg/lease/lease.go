// Package lease 提供集群任务互斥租约。
// 内存实现只约束本进程；Redis 实现约束所有连到同一实例的节点。
// 默认缓存是 Redis 时，Default 走 Redis；否则走本进程内存。
package lease

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"gateway/pkg/cache"
	"gateway/pkg/cache/redis"
	"gateway/pkg/config"
	"gateway/pkg/logger"
	"gateway/pkg/utils/random"
)

// errEmptyToken 表示续期或释放时没有带上持有者 token。
var errEmptyToken = errors.New("租约 token 不能为空")

const minTTL = 3 * time.Millisecond

// Backend 保存租约。同一 key 在有效期内只有一个 token 能持有。
// Hold 写入的 token 含节点和开始时间。Renew 只延长有效期，不改这段内容。
type Backend interface {
	// TryAcquire 在 key 空闲或已过期时写入 token 并设置 ttl。已被其它 token 持有时返回 false。
	TryAcquire(ctx context.Context, key, token string, ttl time.Duration) (bool, error)
	// Renew 仅当 token 仍是持有者时把有效期延长到 ttl。已丢失时返回 false。
	Renew(ctx context.Context, key, token string, ttl time.Duration) (bool, error)
	// Release 仅当 token 仍是持有者时删除租约。
	Release(ctx context.Context, key, token string) error
	// Value 返回未过期的租约值。没有持有者时 ok 为 false。
	Value(ctx context.Context, key string) (string, bool, error)
}

// Holder 当前租约的持有信息。Elapsed 在读取时按 Since 计算，续期不会把 Since 清零。
type Holder struct {
	NodeID  string
	Since   time.Time
	Elapsed time.Duration
}

// currentNodeID 取本进程节点 ID。测试可替换。
var currentNodeID = config.GetNodeId

var (
	defaultMu sync.RWMutex
	custom    Backend
	memOnce   sync.Once
	mem       Backend
	redisOnce sync.Map
)

// NewMemory 返回本进程租约。多节点部署时各进程各有一份，不能互相看见。
func NewMemory() Backend {
	return newMemoryBackend()
}

// NewRedis 用已有的 Redis 缓存连接做租约。各节点必须连同一个 Redis。
func NewRedis(c *redis.RedisCache) (Backend, error) {
	if c == nil {
		return nil, fmt.Errorf("redis缓存不能为空")
	}
	if v, ok := redisOnce.Load(c); ok {
		return v.(Backend), nil
	}
	b := &redisBackend{cache: c}
	actual, _ := redisOnce.LoadOrStore(c, b)
	return actual.(Backend), nil
}

// New 按缓存实例选择后端。具体类型是 Redis 时走 Redis，其它情况走本进程内存。
func New(c cache.Cache) (Backend, error) {
	if rc, ok := c.(*redis.RedisCache); ok && rc != nil {
		return NewRedis(rc)
	}
	return NewMemory(), nil
}

// SetDefault 指定 Default 使用的后端。传入 nil 时恢复为按默认缓存自动选择。
func SetDefault(b Backend) {
	defaultMu.Lock()
	custom = b
	defaultMu.Unlock()
}

// Default 返回全局租约后端。
// 已 SetDefault 时用指定后端。默认缓存是 Redis 时用该连接。否则用本进程内存。
func Default() Backend {
	defaultMu.RLock()
	b := custom
	defaultMu.RUnlock()
	if b != nil {
		return b
	}
	if c := cache.GetDefaultCache(); c != nil {
		if rc, ok := c.(*redis.RedisCache); ok && rc != nil {
			backend, err := NewRedis(rc)
			if err == nil {
				return backend
			}
		}
	}
	memOnce.Do(func() {
		mem = NewMemory()
	})
	return mem
}

// Hold 抢占 key，并在持有期间按 ttl 的三分之一续期。
// release 会停止续期并按 token 删除租约，可以重复调用。
// 续期发现租约已不属于本次持有时，holdCtx 会被取消，任务应停止。
// 没抢到时 ok 为 false，release 为空操作。
func Hold(ctx context.Context, b Backend, key string, ttl time.Duration) (holdCtx context.Context, release func(), ok bool, err error) {
	noop := func() {}
	if ctx == nil {
		ctx = context.Background()
	}
	if b == nil {
		return ctx, noop, false, fmt.Errorf("租约后端不能为空")
	}
	if err = validate(key, ttl); err != nil {
		return ctx, noop, false, err
	}

	since := time.Now()
	token, err := encodeHolder(currentNodeID(), since, random.GenerateUniqueStringWithPrefix("L", 32))
	if err != nil {
		return ctx, noop, false, err
	}
	ok, err = b.TryAcquire(ctx, key, token, ttl)
	if err != nil || !ok {
		return ctx, noop, false, err
	}
	logger.Info("任务租约已持有", "key", key, "nodeId", currentNodeID(), "since", since.Format(time.RFC3339Nano))

	holdCtx, cancel := context.WithCancel(ctx)
	stop := make(chan struct{})
	var once sync.Once
	release = func() {
		once.Do(func() {
			close(stop)
			cancel()
			elapsed := time.Since(since)
			rctx, rcancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer rcancel()
			_ = b.Release(rctx, key, token)
			logger.Info("任务租约已释放", "key", key, "nodeId", currentNodeID(), "elapsed", elapsed.String())
		})
	}

	interval := ttl / 3
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-holdCtx.Done():
				return
			case <-ticker.C:
				renewed, renewErr := b.Renew(holdCtx, key, token, ttl)
				if renewErr != nil || !renewed {
					cancel()
					return
				}
			}
		}
	}()
	return holdCtx, release, true, nil
}

// Exclusive 用 Default 后端执行 fn。没抢到租约时 ran 为 false，且不调用 fn。
// fn 收到的 context 在租约丢失或上游取消时结束。
func Exclusive(ctx context.Context, key string, ttl time.Duration, fn func(context.Context) error) (bool, error) {
	return ExclusiveOn(ctx, Default(), key, ttl, fn)
}

// ExclusiveOn 用指定后端抢到租约后执行 fn，结束时释放。
// 执行期间自动续期。没抢到时 ran 为 false，err 只表示抢锁或 fn 本身的失败。
func ExclusiveOn(ctx context.Context, b Backend, key string, ttl time.Duration, fn func(context.Context) error) (bool, error) {
	if fn == nil {
		return false, fmt.Errorf("任务函数不能为空")
	}
	holdCtx, release, ok, err := Hold(ctx, b, key, ttl)
	if err != nil || !ok {
		return false, err
	}
	defer release()
	if err = fn(holdCtx); err != nil {
		return true, err
	}
	return true, nil
}

// Current 读取 key 当前持有者。无人持有时 ok 为 false。
// 任意节点都能查：内存后端只看本进程，Redis 后端看集群里这一把键。
func Current(ctx context.Context, b Backend, key string) (Holder, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if b == nil {
		return Holder{}, false, fmt.Errorf("租约后端不能为空")
	}
	if err := validateKey(key); err != nil {
		return Holder{}, false, err
	}
	raw, ok, err := b.Value(ctx, key)
	if err != nil || !ok {
		return Holder{}, false, err
	}
	holder, err := decodeHolder(raw, time.Now())
	if err != nil {
		return Holder{}, false, err
	}
	return holder, true, nil
}

func validate(key string, ttl time.Duration) error {
	if err := validateKey(key); err != nil {
		return err
	}
	if ttl < minTTL {
		return fmt.Errorf("租约有效期过短")
	}
	return nil
}

func validateKey(key string) error {
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("租约键不能为空")
	}
	if strings.ContainsAny(key, " \t\r\n") {
		return fmt.Errorf("租约键不能包含空白")
	}
	return nil
}

func storageKey(key string) string {
	return "lease:" + strings.TrimSpace(key)
}
