package asyncqueue

import (
	"context"
	"sync"
	"time"
)

type memoryJob struct {
	job     Job
	status  string
	expire  time.Time
	owner   string
	attempt int
}

// Memory 进程内队列，语义与数据库抢占一致，供测试使用。
type Memory struct {
	mu   sync.Mutex
	jobs []memoryJob
}

// NewMemory 创建空的进程内队列。
func NewMemory() *Memory {
	return &Memory{}
}

// Enqueue 追加一条 pending 任务。
func (m *Memory) Enqueue(_ context.Context, job Job) error {
	if job.ForwardID == "" || job.InstanceID == "" {
		return errInvalidJob
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.jobs = append(m.jobs, memoryJob{job: job, status: StatusPending})
	return nil
}

// Claim 抢到第一条 pending，或 running 已过期的任务。
func (m *Memory) Claim(_ context.Context, instanceID, owner string, lease time.Duration) (Job, bool, error) {
	if instanceID == "" || owner == "" || lease <= 0 {
		return Job{}, false, errInvalidJob
	}
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.jobs {
		item := &m.jobs[i]
		if item.job.InstanceID != instanceID {
			continue
		}
		pending := item.status == StatusPending
		expired := item.status == StatusRunning && !item.expire.After(now)
		if !pending && !expired {
			continue
		}
		item.status = StatusRunning
		item.owner = owner
		item.expire = now.Add(lease)
		item.attempt++
		item.job.Owner = owner
		item.job.Attempt = item.attempt
		if item.job.Timeout <= 0 {
			item.job.Timeout = lease
		}
		return item.job, true, nil
	}
	return Job{}, false, nil
}

// Finish 写回终态。owner 不匹配时不修改。
func (m *Memory) Finish(_ context.Context, tenantID, forwardID, owner, status, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.jobs {
		item := &m.jobs[i]
		if item.job.TenantID != tenantID || item.job.ForwardID != forwardID || item.owner != owner {
			continue
		}
		item.status = status
		return nil
	}
	return nil
}

// Len 返回队列中的任务数。
func (m *Memory) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.jobs)
}
