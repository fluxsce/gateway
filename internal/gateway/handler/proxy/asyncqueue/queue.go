// Package asyncqueue 保存异步转发任务。入队成功后才按路由配置的状态码返回，未配置时是 202。
// 投递由节点抢占一行：pending，或 running 已过期，才能被接走。
package asyncqueue

import (
	"context"
	"sync"
	"time"
)

const (
	// StatusPending 已入队，尚未被节点接走。
	StatusPending = "pending"
	// StatusRunning 某个节点正在投递。
	StatusRunning = "running"
	// StatusDone 投递完成。
	StatusDone = "done"
	// StatusFailed 投递失败且不再自动重试。进程崩溃留下的 running 过期后仍可被其它节点接走。
	StatusFailed = "failed"
)

// Job 一条待投递或已抢到的转发任务。
type Job struct {
	TenantID   string
	ForwardID  string
	InstanceID string
	TraceID    string
	Owner      string
	Payload    string
	Timeout    time.Duration
	Attempt    int
}

// Queue 持久化异步转发队列。
type Queue interface {
	Enqueue(ctx context.Context, job Job) error
	// Claim 抢一条本实例可投递的任务。没有可抢的任务时 ok 为 false。
	Claim(ctx context.Context, instanceID, owner string, lease time.Duration) (Job, bool, error)
	// Finish 仅当 owner 仍是当前节点时写回 done 或 failed。
	Finish(ctx context.Context, tenantID, forwardID, owner, status, lastError string) error
}

var (
	mu       sync.RWMutex
	override Queue
)

// SetDefault 指定进程使用的队列。传入 nil 时恢复为默认数据库队列。
func SetDefault(q Queue) {
	mu.Lock()
	override = q
	mu.Unlock()
}

// Default 返回当前队列。测试注入优先；否则使用默认数据库连接。没有连接时返回 nil。
func Default() Queue {
	mu.RLock()
	q := override
	mu.RUnlock()
	if q != nil {
		return q
	}
	return newDBQueue()
}
