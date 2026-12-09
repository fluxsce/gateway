package lease

import (
	"context"
	"strings"
	"sync"
	"time"
)

// memoryEntry 一条进程内租约。expire 到期后可被其它 token 覆盖。
type memoryEntry struct {
	token  string
	expire time.Time
}

// memoryBackend 用互斥锁保护的进程内租约表。不进入通用内存缓存，避免被容量淘汰清掉。
type memoryBackend struct {
	mu    sync.Mutex
	items map[string]memoryEntry
}

func newMemoryBackend() *memoryBackend {
	return &memoryBackend{items: make(map[string]memoryEntry)}
}

// TryAcquire 写入 token。未过期且 token 不同则放弃。
func (m *memoryBackend) TryAcquire(_ context.Context, key, token string, ttl time.Duration) (bool, error) {
	if err := validate(key, ttl); err != nil {
		return false, err
	}
	if token == "" {
		return false, errEmptyToken
	}
	now := time.Now()
	storeKey := storageKey(key)

	m.mu.Lock()
	defer m.mu.Unlock()

	if e, ok := m.items[storeKey]; ok && now.Before(e.expire) && e.token != token {
		return false, nil
	}
	m.items[storeKey] = memoryEntry{token: token, expire: now.Add(ttl)}
	return true, nil
}

// Renew 只延长仍由该 token 持有的租约，不新建。
func (m *memoryBackend) Renew(_ context.Context, key, token string, ttl time.Duration) (bool, error) {
	if err := validate(key, ttl); err != nil {
		return false, err
	}
	if token == "" {
		return false, errEmptyToken
	}
	now := time.Now()
	storeKey := storageKey(key)

	m.mu.Lock()
	defer m.mu.Unlock()

	e, ok := m.items[storeKey]
	if !ok || e.token != token {
		return false, nil
	}
	e.expire = now.Add(ttl)
	m.items[storeKey] = e
	return true, nil
}

// Release 仅删除 token 匹配的租约。
func (m *memoryBackend) Release(_ context.Context, key, token string) error {
	if strings.TrimSpace(key) == "" || token == "" {
		return nil
	}
	storeKey := storageKey(key)

	m.mu.Lock()
	defer m.mu.Unlock()

	e, ok := m.items[storeKey]
	if !ok || e.token != token {
		return nil
	}
	delete(m.items, storeKey)
	return nil
}

// Value 返回未过期的租约值。
func (m *memoryBackend) Value(_ context.Context, key string) (string, bool, error) {
	if err := validateKey(key); err != nil {
		return "", false, err
	}
	storeKey := storageKey(key)
	now := time.Now()

	m.mu.Lock()
	defer m.mu.Unlock()

	e, ok := m.items[storeKey]
	if !ok || !now.Before(e.expire) {
		return "", false, nil
	}
	return e.token, true, nil
}
