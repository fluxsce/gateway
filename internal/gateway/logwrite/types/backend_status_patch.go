package types

import (
	"sync"
	"time"
)

const pendingBackendStatusTTL = 2 * time.Minute

// backendStatusPatch 是异步转发投递完成后、主表尚未落库时暂存的后端状态。
type backendStatusPatch struct {
	statusCode     int
	responseTimeMs int
	expireAt       time.Time
}

var (
	pendingBackendMu sync.Mutex
	pendingBackend   = map[string]backendStatusPatch{}
)

func pendingBackendKey(tenantID, traceID string) string {
	return tenantID + "\x00" + traceID
}

// RememberBackendStatusPatch 记下待回填的后端状态。主表还在队列里时，由落库路径套上。
func RememberBackendStatusPatch(tenantID, traceID string, statusCode, responseTimeMs int) {
	if tenantID == "" || traceID == "" || statusCode <= 0 {
		return
	}
	now := time.Now()
	pendingBackendMu.Lock()
	defer pendingBackendMu.Unlock()
	prunePendingBackendLocked(now)
	pendingBackend[pendingBackendKey(tenantID, traceID)] = backendStatusPatch{
		statusCode:     statusCode,
		responseTimeMs: responseTimeMs,
		expireAt:       now.Add(pendingBackendStatusTTL),
	}
}

// ForgetBackendStatusPatch 丢掉已经套上或已经 UPDATE 成功的暂存。
func ForgetBackendStatusPatch(tenantID, traceID string) {
	if tenantID == "" || traceID == "" {
		return
	}
	pendingBackendMu.Lock()
	delete(pendingBackend, pendingBackendKey(tenantID, traceID))
	pendingBackendMu.Unlock()
}

// ApplyPendingBackendStatus 若存在待回填状态，就写到访问日志对象上。重复调用不会把总耗时加两次。
func ApplyPendingBackendStatus(log *AccessLog) {
	if log == nil {
		return
	}
	pendingBackendMu.Lock()
	patch, ok := pendingBackend[pendingBackendKey(log.TenantID, log.TraceID)]
	pendingBackendMu.Unlock()
	if !ok {
		return
	}
	ApplyAccessLogBackendStatus(log, patch.statusCode, patch.responseTimeMs)
}

// ApplyPendingBackendStatusBatch 批量落库前套用暂存。一次加锁取出本批需要的状态，避免逐条抢锁。
func ApplyPendingBackendStatusBatch(logs []*AccessLog) {
	if len(logs) == 0 {
		return
	}
	pendingBackendMu.Lock()
	patches := make([]backendStatusPatch, len(logs))
	found := make([]bool, len(logs))
	for i, log := range logs {
		if log == nil {
			continue
		}
		patch, ok := pendingBackend[pendingBackendKey(log.TenantID, log.TraceID)]
		if ok {
			patches[i] = patch
			found[i] = true
		}
	}
	pendingBackendMu.Unlock()
	for i, log := range logs {
		if found[i] {
			ApplyAccessLogBackendStatus(log, patches[i].statusCode, patches[i].responseTimeMs)
		}
	}
}

// ApplyAccessLogBackendStatus 把后端状态码和耗时写到主表对象。已回填过则只校正状态码，不再累加总耗时。
func ApplyAccessLogBackendStatus(log *AccessLog, statusCode, responseTimeMs int) {
	if log == nil || statusCode <= 0 {
		return
	}
	already := log.BackendStatusCode > 0
	log.BackendStatusCode = statusCode
	if responseTimeMs <= 0 {
		return
	}
	if already {
		if log.BackendResponseTimeMs == 0 {
			log.BackendResponseTimeMs = responseTimeMs
		}
		return
	}
	log.BackendResponseTimeMs = responseTimeMs
	log.TotalProcessingTimeMs += responseTimeMs
}

// FinishPendingBackendStatusAfterInsert 处理落库窗口里才到达的回填。
// 对象上已经带了后端状态时只丢掉暂存；仍是 0 且暂存还在时，对刚插入的行做一次 UPDATE。
func FinishPendingBackendStatusAfterInsert(log *AccessLog, patch func(statusCode, responseTimeMs int) error) {
	if log == nil {
		return
	}
	pendingBackendMu.Lock()
	item, ok := pendingBackend[pendingBackendKey(log.TenantID, log.TraceID)]
	pendingBackendMu.Unlock()
	if !ok {
		return
	}
	if log.BackendStatusCode <= 0 && patch != nil {
		_ = patch(item.statusCode, item.responseTimeMs)
		ApplyAccessLogBackendStatus(log, item.statusCode, item.responseTimeMs)
	}
	ForgetBackendStatusPatch(log.TenantID, log.TraceID)
}

// FinishPendingBackendStatusAfterInsertBatch 批量落库后的收尾，语义与单条相同。
func FinishPendingBackendStatusAfterInsertBatch(logs []*AccessLog, patch func(log *AccessLog, statusCode, responseTimeMs int) error) {
	for _, log := range logs {
		FinishPendingBackendStatusAfterInsert(log, func(statusCode, responseTimeMs int) error {
			if patch == nil {
				return nil
			}
			return patch(log, statusCode, responseTimeMs)
		})
	}
}

func prunePendingBackendLocked(now time.Time) {
	for key, patch := range pendingBackend {
		if now.After(patch.expireAt) {
			delete(pendingBackend, key)
		}
	}
}
