package hub0024dao

import (
	"testing"
	"time"

	"gateway/pkg/database/sqlutils"
)

func TestPayloadRowMapsDetailColumns(t *testing.T) {
	columns := []string{
		"forwardId", "gatewayInstanceId", "traceId", "status", "owner",
		"attempt", "timeoutMs", "lastError", "addTime", "startTime",
		"finishTime", "expireTime", "payload",
	}
	if _, err := sqlutils.NewFieldMapper(columns, &payloadRow{}); err != nil {
		t.Fatal(err)
	}
}

func TestPayloadRowDetailReadsSnapshot(t *testing.T) {
	start := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	row := payloadRow{
		ForwardID: "fwd-1",
		TraceID:   "trace-1",
		Status:    "done",
		StartTime: &start,
		Payload:   `{"method":"POST","url":"http://upstream/hook","header":{"X-Test":["a"]},"body":"aGVsbG8="}`,
	}
	detail := row.detail()
	if detail.ForwardID != "fwd-1" || detail.TraceID != "trace-1" || detail.Status != "done" {
		t.Fatalf("row=%+v", detail.Row)
	}
	if detail.Method != "POST" || detail.URL != "http://upstream/hook" || detail.BodyBytes != 5 {
		t.Fatalf("detail=%+v", detail)
	}
	if detail.StartTime == nil || !detail.StartTime.Equal(start) {
		t.Fatalf("startTime=%v", detail.StartTime)
	}
}
