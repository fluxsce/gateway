package types

import "testing"

func TestApplyPendingBackendStatusDoesNotDoubleCount(t *testing.T) {
	RememberBackendStatusPatch("tenant-a", "trace-a", 413, 40)
	t.Cleanup(func() { ForgetBackendStatusPatch("tenant-a", "trace-a") })

	log := &AccessLog{TenantID: "tenant-a", TraceID: "trace-a", TotalProcessingTimeMs: 12}
	ApplyPendingBackendStatus(log)
	if log.BackendStatusCode != 413 || log.BackendResponseTimeMs != 40 || log.TotalProcessingTimeMs != 52 {
		t.Fatalf("首次回填后 status=%d backendMs=%d total=%d", log.BackendStatusCode, log.BackendResponseTimeMs, log.TotalProcessingTimeMs)
	}
	ApplyPendingBackendStatus(log)
	if log.TotalProcessingTimeMs != 52 {
		t.Fatalf("重复回填把总耗时加了两次: %d", log.TotalProcessingTimeMs)
	}
}

func TestFinishPendingBackendStatusAfterInsertPatchesMissedRow(t *testing.T) {
	RememberBackendStatusPatch("tenant-b", "trace-b", 200, 9)
	t.Cleanup(func() { ForgetBackendStatusPatch("tenant-b", "trace-b") })

	log := &AccessLog{TenantID: "tenant-b", TraceID: "trace-b", TotalProcessingTimeMs: 5}
	var patchedStatus, patchedMs int
	FinishPendingBackendStatusAfterInsert(log, func(statusCode, responseTimeMs int) error {
		patchedStatus = statusCode
		patchedMs = responseTimeMs
		return nil
	})
	if patchedStatus != 200 || patchedMs != 9 {
		t.Fatalf("插入窗口漏套时应 UPDATE, status=%d ms=%d", patchedStatus, patchedMs)
	}
	if log.BackendStatusCode != 200 {
		t.Fatalf("对象状态=%d", log.BackendStatusCode)
	}
}
