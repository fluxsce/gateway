package asyncqueue

import (
	"context"
	"testing"
	"time"
)

func TestMemoryClaimIsSingleOwner(t *testing.T) {
	q := NewMemory()
	ctx := context.Background()
	job := Job{TenantID: "default", ForwardID: "f1", InstanceID: "inst", Payload: "{}"}
	if err := q.Enqueue(ctx, job); err != nil {
		t.Fatal(err)
	}
	got, ok, err := q.Claim(ctx, "inst", "node-a", time.Minute)
	if err != nil || !ok || got.ForwardID != "f1" {
		t.Fatalf("first claim ok=%v job=%s err=%v", ok, got.ForwardID, err)
	}
	_, ok, err = q.Claim(ctx, "inst", "node-b", time.Minute)
	if err != nil || ok {
		t.Fatalf("second claim should miss: ok=%v err=%v", ok, err)
	}
	if err = q.Finish(ctx, "default", "f1", "node-b", StatusDone, ""); err != nil {
		t.Fatal(err)
	}
	_, ok, err = q.Claim(ctx, "inst", "node-b", time.Minute)
	if err != nil || ok {
		t.Fatalf("foreign finish must not release the job: ok=%v err=%v", ok, err)
	}
}

func TestMemoryExpiredRunningCanBeTaken(t *testing.T) {
	q := NewMemory()
	ctx := context.Background()
	if err := q.Enqueue(ctx, Job{TenantID: "default", ForwardID: "f2", InstanceID: "inst", Payload: "{}"}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := q.Claim(ctx, "inst", "node-a", 20*time.Millisecond); err != nil || !ok {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)
	got, ok, err := q.Claim(ctx, "inst", "node-b", time.Minute)
	if err != nil || !ok || got.Owner != "node-b" || got.Attempt != 2 {
		t.Fatalf("reclaim ok=%v owner=%s attempt=%d err=%v", ok, got.Owner, got.Attempt, err)
	}
}
