package init

import (
	"context"
	"sync"

	"gateway/internal/gateway/asyncfwd"
)

var asyncForwardOnce sync.Once

// StartAsyncForward 启动进程级异步转发工作器。网关实例只入队并登记代理。
func StartAsyncForward(ctx context.Context) {
	asyncForwardOnce.Do(func() {
		asyncfwd.Start(ctx)
	})
}

// StopAsyncForward 停止工作器并等待当前投递结束。
func StopAsyncForward() {
	asyncfwd.Stop()
}
