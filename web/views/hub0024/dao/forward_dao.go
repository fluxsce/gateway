package hub0024dao

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"gateway/pkg/database"
	"gateway/pkg/database/sqlutils"
)

// Row 是队列列表里的一行。不带请求正文。
type Row struct {
	ForwardID         string     `json:"forwardId" db:"forwardId"`
	GatewayInstanceID string     `json:"gatewayInstanceId" db:"gatewayInstanceId"`
	TraceID           string     `json:"traceId" db:"traceId"`
	Status            string     `json:"status" db:"status"`
	Owner             string     `json:"owner" db:"owner"`
	Attempt           int        `json:"attempt" db:"attempt"`
	TimeoutMs         int        `json:"timeoutMs" db:"timeoutMs"`
	LastError         string     `json:"lastError" db:"lastError"`
	AddTime           time.Time  `json:"addTime" db:"addTime"`
	StartTime         *time.Time `json:"startTime,omitempty" db:"startTime"`
	FinishTime        *time.Time `json:"finishTime,omitempty" db:"finishTime"`
	ExpireTime        *time.Time `json:"expireTime,omitempty" db:"expireTime"`
}

// Detail 是单条任务。正文只给解码后的字节数，不把 base64 带回浏览器。
type Detail struct {
	Row
	Method    string              `json:"method"`
	URL       string              `json:"url"`
	Header    map[string][]string `json:"header,omitempty"`
	BodyBytes int                 `json:"bodyBytes"`
}

// Summary 是各状态数量和本进程工作线程数。
type Summary struct {
	Workers int   `json:"workers"`
	Pending int64 `json:"pending"`
	Running int64 `json:"running"`
	Done    int64 `json:"done"`
	Failed  int64 `json:"failed"`
}

// ForwardDao 查询异步转发队列。
type ForwardDao struct {
	db database.Database
}

// NewForwardDao 创建队列查询。
func NewForwardDao(db database.Database) *ForwardDao {
	return &ForwardDao{db: db}
}

// Query 按租户分页查询。status 只接受 pending、running、done、failed。
func (dao *ForwardDao) Query(ctx context.Context, tenantID, status, traceID, instanceID string, page, pageSize int) ([]Row, int64, error) {
	where, args := listWhere(tenantID, status, traceID, instanceID)
	var counted struct {
		Count int64 `db:"COUNT(*)"`
	}
	err := dao.db.QueryOne(ctx, &counted, "SELECT COUNT(*) FROM HUB_GW_ASYNC_FORWARD "+where, args, true)
	if err != nil {
		return nil, 0, err
	}
	base := "SELECT forwardId, gatewayInstanceId, traceId, status, owner, attempt, timeoutMs, lastError, addTime, startTime, finishTime, expireTime FROM HUB_GW_ASYNC_FORWARD " +
		where + " ORDER BY addTime DESC"
	pagination := sqlutils.NewPaginationInfo(page, pageSize)
	query, pageArgs, err := sqlutils.BuildPaginationQuery(sqlutils.GetDatabaseType(dao.db), base, pagination)
	if err != nil {
		return nil, 0, err
	}
	rows := make([]Row, 0)
	err = dao.db.Query(ctx, &rows, query, append(args, pageArgs...), true)
	if err != nil {
		return nil, 0, err
	}
	return rows, counted.Count, nil
}

// Get 读取一条任务并拆出方法、地址、请求头和正文字节数。
func (dao *ForwardDao) Get(ctx context.Context, tenantID, forwardID string) (*Detail, error) {
	var stored payloadRow
	err := dao.db.QueryOne(ctx, &stored,
		"SELECT forwardId, gatewayInstanceId, traceId, status, owner, attempt, timeoutMs, lastError, addTime, startTime, finishTime, expireTime, payload FROM HUB_GW_ASYNC_FORWARD WHERE tenantId = ? AND forwardId = ? AND activeFlag = 'Y'",
		[]interface{}{tenantID, forwardID}, true)
	if err != nil {
		return nil, err
	}
	return stored.detail(), nil
}

// payloadRow 是详情查询的扫描目标。列映射要求每个字段都有 db 标签，不能嵌入 Row。
type payloadRow struct {
	ForwardID         string     `db:"forwardId"`
	GatewayInstanceID string     `db:"gatewayInstanceId"`
	TraceID           string     `db:"traceId"`
	Status            string     `db:"status"`
	Owner             string     `db:"owner"`
	Attempt           int        `db:"attempt"`
	TimeoutMs         int        `db:"timeoutMs"`
	LastError         string     `db:"lastError"`
	AddTime           time.Time  `db:"addTime"`
	StartTime         *time.Time `db:"startTime"`
	FinishTime        *time.Time `db:"finishTime"`
	ExpireTime        *time.Time `db:"expireTime"`
	Payload           string     `db:"payload"`
}

func (row payloadRow) detail() *Detail {
	detail := &Detail{Row: Row{
		ForwardID:         row.ForwardID,
		GatewayInstanceID: row.GatewayInstanceID,
		TraceID:           row.TraceID,
		Status:            row.Status,
		Owner:             row.Owner,
		Attempt:           row.Attempt,
		TimeoutMs:         row.TimeoutMs,
		LastError:         row.LastError,
		AddTime:           row.AddTime,
		StartTime:         row.StartTime,
		FinishTime:        row.FinishTime,
		ExpireTime:        row.ExpireTime,
	}}
	fillSnapshot(detail, row.Payload)
	return detail
}

// CountByStatus 统计本租户各状态的行数。
func (dao *ForwardDao) CountByStatus(ctx context.Context, tenantID string) (Summary, error) {
	var groups []struct {
		Status string `db:"status"`
		Cnt    int64  `db:"cnt"`
	}
	err := dao.db.Query(ctx, &groups,
		"SELECT status, COUNT(*) AS cnt FROM HUB_GW_ASYNC_FORWARD WHERE tenantId = ? AND activeFlag = 'Y' GROUP BY status",
		[]interface{}{tenantID}, true)
	if err != nil {
		return Summary{}, err
	}
	var summary Summary
	for _, group := range groups {
		switch group.Status {
		case "pending":
			summary.Pending = group.Cnt
		case "running":
			summary.Running = group.Cnt
		case "done":
			summary.Done = group.Cnt
		case "failed":
			summary.Failed = group.Cnt
		}
	}
	return summary, nil
}

func listWhere(tenantID, status, traceID, instanceID string) (string, []interface{}) {
	where := "WHERE tenantId = ? AND activeFlag = 'Y'"
	args := []interface{}{tenantID}
	switch status {
	case "pending", "running", "done", "failed":
		where += " AND status = ?"
		args = append(args, status)
	}
	if traceID != "" {
		where += " AND traceId = ?"
		args = append(args, traceID)
	}
	if instanceID != "" {
		where += " AND gatewayInstanceId = ?"
		args = append(args, instanceID)
	}
	return where, args
}

func fillSnapshot(detail *Detail, payload string) {
	var snap struct {
		Method string              `json:"method"`
		URL    string              `json:"url"`
		Header map[string][]string `json:"header"`
		Body   string              `json:"body"`
	}
	if err := json.Unmarshal([]byte(payload), &snap); err != nil {
		return
	}
	detail.Method = snap.Method
	detail.URL = snap.URL
	detail.Header = snap.Header
	detail.BodyBytes = encodedBodyBytes(snap.Body)
}

func encodedBodyBytes(body string) int {
	if body == "" {
		return 0
	}
	pad := 0
	if strings.HasSuffix(body, "==") {
		pad = 2
	} else if strings.HasSuffix(body, "=") {
		pad = 1
	}
	size := len(body)/4*3 - pad
	if size < 0 {
		return 0
	}
	return size
}
