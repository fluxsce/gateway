package asyncfwd

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"gateway/internal/gateway/handler/proxy/asyncqueue"
)

type dispatchFunc func(asyncqueue.Job) error

func (f dispatchFunc) DispatchAsyncJob(job asyncqueue.Job) error {
	return f(job)
}

func TestWorkerDeliversRegisteredInstance(t *testing.T) {
	queue := asyncqueue.NewMemory()
	asyncqueue.SetDefault(queue)
	t.Cleanup(func() { asyncqueue.SetDefault(nil) })

	var mu sync.Mutex
	var got string
	Register("inst-worker", func() Dispatcher {
		return dispatchFunc(func(job asyncqueue.Job) error {
			mu.Lock()
			got = job.ForwardID
			mu.Unlock()
			return nil
		})
	})
	t.Cleanup(func() { Unregister("inst-worker") })

	if err := queue.Enqueue(context.Background(), asyncqueue.Job{
		TenantID: "default", ForwardID: "fwd-1", InstanceID: "inst-worker", Payload: "{}",
	}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	Start(ctx)
	t.Cleanup(func() {
		cancel()
		Stop()
	})

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		id := got
		mu.Unlock()
		if id == "fwd-1" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("工作器没有投递已登记实例的任务")
}

func TestUnregisterWaitsForDispatch(t *testing.T) {
	queue := asyncqueue.NewMemory()
	asyncqueue.SetDefault(queue)
	t.Cleanup(func() { asyncqueue.SetDefault(nil) })

	started := make(chan struct{})
	release := make(chan struct{})
	Register("inst-wait", func() Dispatcher {
		return dispatchFunc(func(asyncqueue.Job) error {
			close(started)
			<-release
			return errors.New("上游失败")
		})
	})

	if err := queue.Enqueue(context.Background(), asyncqueue.Job{
		TenantID: "default", ForwardID: "fwd-2", InstanceID: "inst-wait", Payload: "{}",
	}); err != nil {
		t.Fatal(err)
	}

	go drainInstance(context.Background(), "inst-wait", "node-a")
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("投递没有开始")
	}

	finished := make(chan struct{})
	go func() {
		Unregister("inst-wait")
		close(finished)
	}()
	select {
	case <-finished:
		t.Fatal("投递尚未结束时摘掉了实例")
	case <-time.After(80 * time.Millisecond):
	}
	close(release)
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("投递结束后没有摘掉实例")
	}
}
