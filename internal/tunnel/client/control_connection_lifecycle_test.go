package client

import (
	"fmt"
	"net"
	"testing"
	"time"

	"gateway/internal/tunnel/types"
)

func newTestControlConnection() *controlConnection {
	tc := &tunnelClient{
		config: &types.TunnelClient{
			TunnelClientId: "test-client",
			ClientName:     "test",
		},
	}
	return NewControlConnection(tc).(*controlConnection)
}

func waitWG(t *testing.T, cc *controlConnection, timeout time.Duration) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		cc.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
		t.Fatalf("timeout waiting for control loops to exit (generation=%d)", cc.generation.Load())
	}
}

func TestMessageProcessLoop_ExitsOnHandleConnectionError(t *testing.T) {
	cc := newTestControlConnection()
	gen, loopCtx := cc.beginGeneration()

	server, client := net.Pipe()
	defer server.Close()

	cc.connMutex.Lock()
	cc.conn = client
	cc.connMutex.Unlock()

	cc.wg.Add(1)
	go cc.messageProcessLoop(gen, loopCtx)

	time.Sleep(20 * time.Millisecond)
	cc.handleConnectionError(fmt.Errorf("simulated connection reset"))

	waitWG(t, cc, 2*time.Second)
}

func TestBeginGeneration_DoesNotLeakProcessLoops(t *testing.T) {
	cc := newTestControlConnection()

	for i := 0; i < 64; i++ {
		gen, loopCtx := cc.beginGeneration()
		cc.wg.Add(1)
		go cc.messageProcessLoop(gen, loopCtx)
	}

	cc.stopConnectionLoops(2 * time.Second)

	start := time.Now()
	cc.stopConnectionLoops(2 * time.Second)
	if elapsed := time.Since(start); elapsed > 300*time.Millisecond {
		t.Fatalf("expected loops already stopped, second stop took %v", elapsed)
	}
	if got := cc.generation.Load(); got != 64 {
		t.Fatalf("generation = %d, want 64", got)
	}
}

func TestReceiveLoop_EOFCancelsProcessLoop(t *testing.T) {
	cc := newTestControlConnection()
	gen, loopCtx := cc.beginGeneration()

	server, client := net.Pipe()

	cc.connMutex.Lock()
	cc.conn = client
	cc.connMutex.Unlock()

	cc.wg.Add(2)
	go cc.receiveLoop(gen, loopCtx)
	go cc.messageProcessLoop(gen, loopCtx)

	time.Sleep(20 * time.Millisecond)
	_ = server.Close() // client read -> EOF

	waitWG(t, cc, 3*time.Second)
}
