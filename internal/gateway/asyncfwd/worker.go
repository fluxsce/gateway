// Package asyncfwd 投递已经入队的异步转发。
// 网关实例只把当前代理登记进来，不在自己的启动流程里消费队列。
package asyncfwd

import (
	"context"
	"sync"
	"time"

	"gateway/internal/gateway/handler/proxy/asyncqueue"
	"gateway/pkg/config"
	"gateway/pkg/logger"
	"gateway/pkg/syssetting"
)

const (
	pollInterval   = time.Second
	claimBatch     = 8
	defaultLease   = 60 * time.Second
	defaultWorkers = 4
	maxWorkers     = 32
)

// Dispatcher 按队列快照转发一次。由正在运行的网关实例提供。
type Dispatcher interface {
	DispatchAsyncJob(job asyncqueue.Job) error
}

type source func() Dispatcher

type entry struct {
	current source
	wg      sync.WaitGroup
}

var (
	regMu sync.Mutex
	reg   = map[string]*entry{}

	lifeMu         sync.Mutex
	current        *run
	startedWorkers int
)

// run 是一次进程级工作器。停止时只等这一代，不和下一轮共用等待组。
type run struct {
	cancel context.CancelFunc
	done   chan struct{}
	wg     sync.WaitGroup
	slots  []context.CancelFunc
}

// Register 登记实例当前使用的代理。热更新时再次登记只替换取值，不重置正在投递的任务。
func Register(instanceID string, current source) {
	if instanceID == "" || current == nil {
		return
	}
	regMu.Lock()
	defer regMu.Unlock()
	if existing := reg[instanceID]; existing != nil {
		existing.current = current
		return
	}
	reg[instanceID] = &entry{current: current}
}

// Unregister 摘掉实例并等待它正在投递的任务结束。
func Unregister(instanceID string) {
	if instanceID == "" {
		return
	}
	regMu.Lock()
	existing := reg[instanceID]
	delete(reg, instanceID)
	regMu.Unlock()
	if existing != nil {
		existing.wg.Wait()
	}
}

// WorkerCount 返回本进程正在使用的工作线程数。尚未启动时返回环境设置里的值。
func WorkerCount() int {
	lifeMu.Lock()
	n := startedWorkers
	lifeMu.Unlock()
	if n > 0 {
		return n
	}
	return desiredWorkerCount()
}

func desiredWorkerCount() int {
	n := syssetting.GetAsyncForwardForSchedule().Workers
	if n < 1 {
		return defaultWorkers
	}
	if n > maxWorkers {
		return maxWorkers
	}
	return n
}

// Start 启动进程级工作器。父上下文取消后，当前这条投递完成即退出，不再抢下一条。
// 线程数来自环境设置。保存后约一秒内增减线程，不读取配置文件。
func Start(parent context.Context) {
	if parent == nil {
		parent = context.Background()
	}
	lifeMu.Lock()
	defer lifeMu.Unlock()
	if current != nil {
		return
	}
	ctx, stop := context.WithCancel(parent)
	generation := &run{cancel: stop, done: make(chan struct{})}
	generation.reconcile(ctx)
	current = generation
	go generation.supervise(ctx)
	logger.Info("异步转发工作器已启动", "workers", startedWorkers)
}

// Stop 停止工作器并等待当前投递结束。
func Stop() {
	lifeMu.Lock()
	generation := current
	current = nil
	lifeMu.Unlock()
	if generation == nil {
		return
	}
	generation.cancel()
	<-generation.done
}

func (r *run) supervise(ctx context.Context) {
	defer close(r.done)
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			lifeMu.Lock()
			for _, cancel := range r.slots {
				cancel()
			}
			lifeMu.Unlock()
			r.wg.Wait()
			return
		case <-ticker.C:
			lifeMu.Lock()
			if current == r {
				r.reconcile(ctx)
			}
			lifeMu.Unlock()
		}
	}
}

func (r *run) reconcile(parent context.Context) {
	want := desiredWorkerCount()
	for len(r.slots) < want {
		workerCtx, cancel := context.WithCancel(parent)
		r.slots = append(r.slots, cancel)
		r.wg.Add(1)
		go func() {
			defer r.wg.Done()
			loop(workerCtx)
		}()
	}
	for len(r.slots) > want {
		cancel := r.slots[len(r.slots)-1]
		r.slots = r.slots[:len(r.slots)-1]
		cancel()
	}
	startedWorkers = len(r.slots)
}

func loop(ctx context.Context) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	owner := config.GetNodeId()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for _, instanceID := range instanceIDs() {
				if ctx.Err() != nil {
					return
				}
				drainInstance(ctx, instanceID, owner)
			}
		}
	}
}

func instanceIDs() []string {
	regMu.Lock()
	defer regMu.Unlock()
	ids := make([]string, 0, len(reg))
	for id := range reg {
		ids = append(ids, id)
	}
	return ids
}

func acquire(instanceID string) (Dispatcher, func(), bool) {
	regMu.Lock()
	defer regMu.Unlock()
	existing := reg[instanceID]
	if existing == nil || existing.current == nil {
		return nil, nil, false
	}
	dispatcher := existing.current()
	if dispatcher == nil {
		return nil, nil, false
	}
	existing.wg.Add(1)
	return dispatcher, existing.wg.Done, true
}

func drainInstance(ctx context.Context, instanceID, owner string) {
	queue := asyncqueue.Default()
	if queue == nil {
		return
	}
	for i := 0; i < claimBatch; i++ {
		if ctx.Err() != nil {
			return
		}
		if !deliverOne(ctx, queue, instanceID, owner) {
			return
		}
	}
}

// deliverOne 抢一条并投递。没有可抢的任务或实例已摘掉时返回 false。
// release 放在 defer 里，投递中途 panic 也不会让 Unregister 一直等。
func deliverOne(ctx context.Context, queue asyncqueue.Queue, instanceID, owner string) bool {
	if ctx.Err() != nil {
		return false
	}
	dispatcher, release, ok := acquire(instanceID)
	if !ok {
		return false
	}
	defer release()
	claimCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	job, claimed, err := queue.Claim(claimCtx, instanceID, owner, defaultLease)
	cancel()
	if err != nil || !claimed {
		if err != nil {
			logger.Warn("抢占异步转发失败", "error", err.Error(), "instanceId", instanceID)
		}
		return false
	}
	dispatchErr := dispatcher.DispatchAsyncJob(job)
	status := asyncqueue.StatusDone
	message := ""
	if dispatchErr != nil {
		message = dispatchErr.Error()
		logger.Error("异步转发投递失败", "forwardId", job.ForwardID, "attempt", job.Attempt, "error", message)
		if job.Attempt < 3 {
			status = asyncqueue.StatusPending
		} else {
			status = asyncqueue.StatusFailed
		}
	}
	if err = queue.Finish(context.Background(), job.TenantID, job.ForwardID, owner, status, message); err != nil {
		logger.Warn("回写异步转发结果失败", "forwardId", job.ForwardID, "error", err.Error())
	}
	return true
}
