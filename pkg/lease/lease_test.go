package lease

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestMemorySecondTokenWaitsUntilRelease(t *testing.T) {
	b := NewMemory()
	ctx := context.Background()
	ok, err := b.TryAcquire(ctx, "cleanup", "a", time.Second)
	if err != nil || !ok {
		t.Fatalf("first acquire: ok=%v err=%v", ok, err)
	}
	ok, err = b.TryAcquire(ctx, "cleanup", "b", time.Second)
	if err != nil || ok {
		t.Fatalf("second acquire should miss: ok=%v err=%v", ok, err)
	}
	if err = b.Release(ctx, "cleanup", "b"); err != nil {
		t.Fatal(err)
	}
	ok, err = b.TryAcquire(ctx, "cleanup", "b", time.Second)
	if err != nil || ok {
		t.Fatalf("foreign release must not drop the lease: ok=%v err=%v", ok, err)
	}
	if err = b.Release(ctx, "cleanup", "a"); err != nil {
		t.Fatal(err)
	}
	ok, err = b.TryAcquire(ctx, "cleanup", "b", time.Second)
	if err != nil || !ok {
		t.Fatalf("acquire after release: ok=%v err=%v", ok, err)
	}
}

func TestMemoryExpiredTokenCanBeTaken(t *testing.T) {
	b := NewMemory()
	ctx := context.Background()
	ok, err := b.TryAcquire(ctx, "rollup", "a", 40*time.Millisecond)
	if err != nil || !ok {
		t.Fatalf("acquire: ok=%v err=%v", ok, err)
	}
	time.Sleep(60 * time.Millisecond)
	ok, err = b.TryAcquire(ctx, "rollup", "b", time.Second)
	if err != nil || !ok {
		t.Fatalf("acquire after expiry: ok=%v err=%v", ok, err)
	}
}

func TestHoldRenewKeepsOthersOut(t *testing.T) {
	b := NewMemory()
	ctx := context.Background()
	_, release, ok, err := Hold(ctx, b, "export", 90*time.Millisecond)
	if err != nil || !ok {
		t.Fatalf("hold: ok=%v err=%v", ok, err)
	}
	time.Sleep(140 * time.Millisecond)
	ran, err := ExclusiveOn(ctx, b, "export", time.Second, func(context.Context) error { return nil })
	if err != nil || ran {
		t.Fatalf("renewed lease should block others: ran=%v err=%v", ran, err)
	}
	release()
	ran, err = ExclusiveOn(ctx, b, "export", time.Second, func(context.Context) error { return nil })
	if err != nil || !ran {
		t.Fatalf("after release: ran=%v err=%v", ran, err)
	}
}

func TestExclusiveOnSingleFlight(t *testing.T) {
	b := NewMemory()
	ctx := context.Background()
	started := make(chan struct{})
	unblock := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ran, err := ExclusiveOn(ctx, b, "job", time.Second, func(context.Context) error {
			close(started)
			<-unblock
			return nil
		})
		if err != nil || !ran {
			t.Errorf("holder: ran=%v err=%v", ran, err)
		}
	}()

	<-started
	ran, err := ExclusiveOn(ctx, b, "job", time.Second, func(context.Context) error {
		t.Error("second call should not enter")
		return nil
	})
	if err != nil || ran {
		t.Fatalf("second call: ran=%v err=%v", ran, err)
	}
	close(unblock)
	wg.Wait()
}

func TestDifferentKeysDoNotBlock(t *testing.T) {
	b := NewMemory()
	ctx := context.Background()
	ok, err := b.TryAcquire(ctx, "a", "t1", time.Second)
	if err != nil || !ok {
		t.Fatal(err)
	}
	ok, err = b.TryAcquire(ctx, "b", "t2", time.Second)
	if err != nil || !ok {
		t.Fatalf("other key: ok=%v err=%v", ok, err)
	}
}

func TestRejectsEmpty(t *testing.T) {
	b := NewMemory()
	ctx := context.Background()
	if _, err := b.TryAcquire(ctx, "", "t", time.Second); err == nil {
		t.Fatal("empty key")
	}
	if _, err := b.TryAcquire(ctx, "k", "t", time.Millisecond); err == nil {
		t.Fatal("short ttl")
	}
	ran, err := ExclusiveOn(ctx, b, "k", time.Second, nil)
	if err == nil || ran {
		t.Fatalf("nil fn: ran=%v err=%v", ran, err)
	}
}

func TestCurrentShowsNodeAndElapsed(t *testing.T) {
	prev := currentNodeID
	currentNodeID = func() string { return "pod-a" }
	t.Cleanup(func() { currentNodeID = prev })

	b := NewMemory()
	ctx := context.Background()
	_, release, ok, err := Hold(ctx, b, "export", time.Second)
	if err != nil || !ok {
		t.Fatalf("hold: ok=%v err=%v", ok, err)
	}
	defer release()

	time.Sleep(30 * time.Millisecond)
	first, held, err := Current(ctx, b, "export")
	if err != nil || !held {
		t.Fatalf("current: held=%v err=%v", held, err)
	}
	if first.NodeID != "pod-a" {
		t.Fatalf("nodeId=%s", first.NodeID)
	}
	if first.Elapsed < 20*time.Millisecond {
		t.Fatalf("elapsed=%s", first.Elapsed)
	}

	time.Sleep(20 * time.Millisecond)
	second, held, err := Current(ctx, b, "export")
	if err != nil || !held {
		t.Fatalf("current again: held=%v err=%v", held, err)
	}
	if !second.Since.Equal(first.Since) {
		t.Fatalf("since changed: %s -> %s", first.Since, second.Since)
	}
	if second.Elapsed <= first.Elapsed {
		t.Fatalf("elapsed did not grow: %s -> %s", first.Elapsed, second.Elapsed)
	}

	release()
	_, held, err = Current(ctx, b, "export")
	if err != nil || held {
		t.Fatalf("after release: held=%v err=%v", held, err)
	}
}

func TestSetDefaultOverridesMemory(t *testing.T) {
	b := NewMemory()
	SetDefault(b)
	t.Cleanup(func() { SetDefault(nil) })
	if Default() != b {
		t.Fatal("SetDefault should win")
	}
	SetDefault(nil)
	if Default() == nil {
		t.Fatal("cleared default")
	}
}
