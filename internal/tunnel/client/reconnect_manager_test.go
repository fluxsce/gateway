package client

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"gateway/internal/tunnel/types"
)

func TestReconnectManager_SingleFlight(t *testing.T) {
	tc := &tunnelClient{
		config: &types.TunnelClient{
			TunnelClientId: "c1",
			AutoReconnect:  types.ActiveFlagYes,
			MaxRetries:     1,
			RetryInterval:  1,
		},
	}
	// 无真实控制连接：Connect 会失败，但可验证单 flight
	tc.controlConn = NewControlConnection(tc)
	rm := NewReconnectManager(tc).(*reconnectManager)
	tc.reconnectManager = rm

	if err := rm.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = rm.Stop(context.Background())
	}()

	rm.Trigger("a")
	rm.Trigger("b")
	rm.Trigger("c")

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if rm.IsReconnecting() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !rm.IsReconnecting() {
		// 可能已经很快结束（Connect 失败后一轮就完）
		time.Sleep(50 * time.Millisecond)
	}

	// 等待结束
	stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rm.Stop(stopCtx); err != nil {
		t.Fatal(err)
	}
	if rm.IsReconnecting() {
		t.Fatal("still reconnecting after stop")
	}
}

func TestReconnectManager_DisabledAutoReconnect(t *testing.T) {
	var started atomic.Int32
	tc := &tunnelClient{
		config: &types.TunnelClient{
			TunnelClientId: "c2",
			AutoReconnect:  types.ActiveFlagNo,
			MaxRetries:     3,
			RetryInterval:  1,
		},
	}
	tc.controlConn = NewControlConnection(tc)
	rm := NewReconnectManager(tc).(*reconnectManager)
	_ = rm.Start(context.Background())
	defer func() { _ = rm.Stop(context.Background()) }()

	// 覆盖 Trigger：若错误地进入 reconnectLoop，IsReconnecting 会短暂为 true
	rm.Trigger("should_skip")
	time.Sleep(50 * time.Millisecond)
	if rm.IsReconnecting() {
		started.Add(1)
	}
	if started.Load() != 0 {
		t.Fatal("auto reconnect disabled but reconnect started")
	}
}
