package client

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"gateway/internal/tunnel/types"
	"gateway/pkg/logger"
)

// ReconnectManager 断线重连管理（单 flight）。
// 心跳与连接错误只负责 Trigger，不各自起重连循环。
type ReconnectManager interface {
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
	Trigger(reason string)
	IsReconnecting() bool
}

// reconnectManager 重连状态机实现。
type reconnectManager struct {
	client *tunnelClient

	mutex        sync.Mutex
	running      bool
	reconnecting bool
	ctx          context.Context
	cancel       context.CancelFunc
	wg           sync.WaitGroup
}

// NewReconnectManager 创建重连管理器。
func NewReconnectManager(client *tunnelClient) ReconnectManager {
	return &reconnectManager{client: client}
}

// Start 启动重连管理器（允许接受 Trigger）。
func (rm *reconnectManager) Start(ctx context.Context) error {
	rm.mutex.Lock()
	defer rm.mutex.Unlock()
	if rm.running {
		return nil
	}
	rm.ctx, rm.cancel = context.WithCancel(ctx)
	rm.running = true
	logger.Info("Reconnect manager started", map[string]interface{}{
		"clientId": rm.client.config.TunnelClientId,
	})
	return nil
}

// Stop 停止重连并等待进行中的重连结束。
func (rm *reconnectManager) Stop(ctx context.Context) error {
	rm.mutex.Lock()
	if !rm.running {
		rm.mutex.Unlock()
		return nil
	}
	rm.running = false
	rm.mutex.Unlock()

	if rm.cancel != nil {
		rm.cancel()
	}

	done := make(chan struct{})
	go func() {
		rm.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		logger.Info("Reconnect manager stopped", map[string]interface{}{
			"clientId": rm.client.config.TunnelClientId,
		})
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// IsReconnecting 是否正在重连。
func (rm *reconnectManager) IsReconnecting() bool {
	rm.mutex.Lock()
	defer rm.mutex.Unlock()
	return rm.reconnecting
}

// Trigger 触发一次重连（单 flight；未启用自动重连则忽略）。
func (rm *reconnectManager) Trigger(reason string) {
	if rm.client.config.AutoReconnect == types.ActiveFlagNo {
		logger.Warn("Auto reconnect disabled, skip trigger", map[string]interface{}{
			"reason":   reason,
			"clientId": rm.client.config.TunnelClientId,
		})
		return
	}

	rm.mutex.Lock()
	if !rm.running || rm.reconnecting {
		rm.mutex.Unlock()
		return
	}
	rm.reconnecting = true
	rm.wg.Add(1)
	rm.mutex.Unlock()

	logger.Info("Reconnect triggered", map[string]interface{}{
		"reason":   reason,
		"clientId": rm.client.config.TunnelClientId,
	})
	go rm.reconnectLoop(reason)
}

func (rm *reconnectManager) reconnectLoop(reason string) {
	defer rm.wg.Done()
	defer func() {
		rm.mutex.Lock()
		rm.reconnecting = false
		rm.mutex.Unlock()
	}()

	maxRetries := rm.client.config.MaxRetries
	if maxRetries <= 0 {
		maxRetries = 10
	}

	for attempt := 1; attempt <= maxRetries; attempt++ {
		select {
		case <-rm.ctx.Done():
			return
		default:
		}

		logger.Info("Attempting to reconnect", map[string]interface{}{
			"attempt":  attempt,
			"reason":   reason,
			"clientId": rm.client.config.TunnelClientId,
		})

		if err := rm.attemptReconnect(); err != nil {
			logger.Error("Reconnect attempt failed", map[string]interface{}{
				"attempt": attempt,
				"error":   err.Error(),
			})
			// Token 不一致属于配置问题，刷库后再失败则停止空转（避免几百次无效重试）
			if strings.Contains(strings.ToLower(err.Error()), "invalid token") {
				logger.Error("Reconnect aborted due to invalid token after config refresh", map[string]interface{}{
					"clientId": rm.client.config.TunnelClientId,
					"attempt":  attempt,
				})
				return
			}
			if attempt < maxRetries {
				interval := rm.calculateBackoffInterval(attempt)
				select {
				case <-rm.ctx.Done():
					return
				case <-time.After(interval):
				}
			}
			continue
		}

		logger.Info("Reconnect successful", map[string]interface{}{
			"attempt":  attempt,
			"clientId": rm.client.config.TunnelClientId,
		})
		return
	}

	logger.Error("All reconnect attempts failed", map[string]interface{}{
		"maxRetries": maxRetries,
		"reason":     reason,
		"clientId":   rm.client.config.TunnelClientId,
	})
}

// refreshConfigFromDB 用库中最新连接配置覆盖内存，供重连前调用。
func (rm *reconnectManager) refreshConfigFromDB() {
	if rm.client == nil || rm.client.clientRepository == nil || rm.client.config == nil {
		return
	}
	latest, err := rm.client.clientRepository.GetByID(context.Background(), rm.client.config.TunnelClientId)
	if err != nil || latest == nil {
		logger.Warn("Failed to refresh client config before reconnect", map[string]interface{}{
			"clientId": rm.client.config.TunnelClientId,
			"error":    fmt.Sprintf("%v", err),
		})
		return
	}
	rm.client.ApplyConnectionConfig(latest)
}

func (rm *reconnectManager) attemptReconnect() error {
	// 每次重连前读库，避免界面 Token/地址已改、内存仍用旧值导致 invalid token 空转
	rm.refreshConfigFromDB()

	disconnectCtx, disconnectCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer disconnectCancel()

	disconnectDone := make(chan error, 1)
	go func() {
		disconnectDone <- rm.client.controlConn.Disconnect(disconnectCtx)
	}()

	select {
	case err := <-disconnectDone:
		if err != nil && err != context.DeadlineExceeded {
			logger.Warn("Failed to disconnect cleanly during reconnect", map[string]interface{}{
				"error": err.Error(),
			})
		}
	case <-time.After(6 * time.Second):
		logger.Warn("Disconnect timeout during reconnect, forcing cleanup", nil)
	}

	if err := rm.client.controlConn.Connect(rm.ctx, rm.client.config.ServerAddress, rm.client.config.ServerPort); err != nil {
		return fmt.Errorf("failed to reconnect: %w", err)
	}

	time.Sleep(100 * time.Millisecond)

	maxWait := 2 * time.Second
	waitInterval := 100 * time.Millisecond
	waited := time.Duration(0)
	for !rm.client.IsConnected() && waited < maxWait {
		time.Sleep(waitInterval)
		waited += waitInterval
	}
	if !rm.client.IsConnected() {
		return fmt.Errorf("connection established but not fully ready after %v", waited)
	}

	logger.Info("Waiting for server to complete client registration", map[string]interface{}{
		"clientId": rm.client.config.TunnelClientId,
	})
	time.Sleep(500 * time.Millisecond)

	connectTime := time.Now()
	rm.client.config.ConnectionStatus = types.ConnectionStatusConnected
	rm.client.config.LastConnectTime = &connectTime
	rm.client.config.ReconnectCount++

	if rm.client.clientRepository != nil {
		if err := rm.client.clientRepository.UpdateConnectionStatus(
			context.Background(),
			rm.client.config.TunnelClientId,
			types.ConnectionStatusConnected,
			&connectTime,
		); err != nil {
			logger.Error("Failed to update connection status in database", map[string]interface{}{
				"clientId": rm.client.config.TunnelClientId,
				"error":    err.Error(),
			})
		}
		if err := rm.client.clientRepository.UpdateReconnectInfo(
			context.Background(),
			rm.client.config.TunnelClientId,
			rm.client.config.ReconnectCount,
			0,
		); err != nil {
			logger.Error("Failed to update reconnect info in database", map[string]interface{}{
				"clientId": rm.client.config.TunnelClientId,
				"error":    err.Error(),
			})
		}
	}

	if err := rm.reregisterServices(); err != nil {
		logger.Error("Failed to re-register services after reconnection", map[string]interface{}{
			"clientId": rm.client.config.TunnelClientId,
			"error":    err.Error(),
		})
	}
	return nil
}

func (rm *reconnectManager) reregisterServices() error {
	if rm.client.serviceRepository == nil {
		return nil
	}
	services, err := rm.client.serviceRepository.GetByClientID(
		context.Background(),
		rm.client.config.TunnelClientId,
	)
	if err != nil {
		return fmt.Errorf("failed to query services from database: %w", err)
	}
	if len(services) == 0 {
		return nil
	}

	successCount := 0
	failureCount := 0
	for _, service := range services {
		if service.ActiveFlag != types.ActiveFlagYes {
			continue
		}
		maxRetries := 5
		retryInterval := 1 * time.Second
		registered := false
		for attempt := 1; attempt <= maxRetries && !registered; attempt++ {
			registerCtx, registerCancel := context.WithTimeout(context.Background(), 30*time.Second)
			err := rm.client.RegisterService(registerCtx, service)
			registerCancel()
			if err != nil {
				errMsg := err.Error()
				isClientNotRegistered := strings.Contains(errMsg, "is not registered") ||
					strings.Contains(errMsg, "not registered")
				logger.Error("Failed to re-register service after reconnection", map[string]interface{}{
					"serviceId":             service.TunnelServiceId,
					"attempt":               attempt,
					"error":                 errMsg,
					"isClientNotRegistered": isClientNotRegistered,
				})
				if isClientNotRegistered && attempt < maxRetries {
					time.Sleep(time.Duration(attempt) * time.Second)
				} else if attempt < maxRetries {
					time.Sleep(retryInterval)
					retryInterval *= 2
				} else {
					failureCount++
				}
				continue
			}
			successCount++
			registered = true
		}
	}

	logger.Info("Service re-registration completed", map[string]interface{}{
		"clientId":     rm.client.config.TunnelClientId,
		"successCount": successCount,
		"failureCount": failureCount,
	})
	if failureCount > 0 && successCount == 0 {
		return fmt.Errorf("all %d services failed to re-register", failureCount)
	}
	return nil
}

func (rm *reconnectManager) calculateBackoffInterval(attempt int) time.Duration {
	baseInterval := time.Duration(rm.client.config.RetryInterval) * time.Second
	if baseInterval <= 0 {
		baseInterval = 5 * time.Second
	}
	maxInterval := 300 * time.Second
	backoff := float64(baseInterval) * math.Pow(2, float64(attempt-1))
	interval := time.Duration(backoff)
	if interval > maxInterval {
		interval = maxInterval
	}
	return interval
}
