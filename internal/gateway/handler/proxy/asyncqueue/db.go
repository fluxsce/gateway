package asyncqueue

import (
	"context"
	"errors"
	"time"

	"fmt"

	"gateway/pkg/database"
	"gateway/pkg/utils/random"
)

// errInvalidJob 表示任务缺少投递所需的标识。
var errInvalidJob = errors.New("异步转发任务不完整")

const claimBatch = 8

type forwardRow struct {
	TenantID   string `db:"tenantId"`
	ForwardID  string `db:"forwardId"`
	InstanceID string `db:"gatewayInstanceId"`
	TraceID    string `db:"traceId"`
	Payload    string `db:"payload"`
	TimeoutMs  int    `db:"timeoutMs"`
	Attempt    int    `db:"attempt"`
}

type dbQueue struct {
	db database.Database
}

func newDBQueue() Queue {
	db := database.GetDefaultConnection()
	if db == nil {
		return nil
	}
	return &dbQueue{db: db}
}

// Enqueue 写入 pending 行。失败时调用方不得返回 202。
func (q *dbQueue) Enqueue(ctx context.Context, job Job) error {
	if q == nil || q.db == nil {
		return errors.New("异步转发队列不可用")
	}
	if job.TenantID == "" || job.ForwardID == "" || job.InstanceID == "" || job.Payload == "" {
		return errInvalidJob
	}
	now := time.Now()
	who := job.Owner
	if who == "" {
		who = "gateway"
	}
	_, err := q.db.Exec(ctx, `
		INSERT INTO HUB_GW_ASYNC_FORWARD (
			tenantId, forwardId, gatewayInstanceId, traceId, status, owner, expireTime,
			timeoutMs, attempt, payload,
			addTime, addWho, editTime, editWho, oprSeqFlag, currentVersion, activeFlag
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, []interface{}{
		job.TenantID, job.ForwardID, job.InstanceID, job.TraceID, StatusPending, "", now,
		int(job.Timeout / time.Millisecond), 0, job.Payload,
		now, who, now, who, random.GenerateUniqueStringWithPrefix("", 32), 1, "Y",
	}, true)
	return err
}

// Claim 先查出候选，再按主键条件更新。两个节点同时更新同一行时只有一行受影响。
func (q *dbQueue) Claim(ctx context.Context, instanceID, owner string, lease time.Duration) (Job, bool, error) {
	if q == nil || q.db == nil {
		return Job{}, false, errors.New("异步转发队列不可用")
	}
	if instanceID == "" || owner == "" || lease <= 0 {
		return Job{}, false, errInvalidJob
	}
	now := time.Now()
	query := `
		SELECT tenantId, forwardId, gatewayInstanceId, traceId, payload, timeoutMs, attempt
		FROM HUB_GW_ASYNC_FORWARD
		WHERE gatewayInstanceId = ? AND activeFlag = 'Y'
		  AND (status = ? OR (status = ? AND expireTime < ?))
		ORDER BY addTime
	` + claimLimit(q.db)
	var rows []forwardRow
	if err := q.db.Query(ctx, &rows, query, []interface{}{instanceID, StatusPending, StatusRunning, now}, true); err != nil {
		return Job{}, false, err
	}
	for _, row := range rows {
		hold := time.Duration(row.TimeoutMs) * time.Millisecond
		if hold < lease {
			hold = lease
		}
		expire := now.Add(hold + 30*time.Second)
		n, err := q.db.Exec(ctx, `
			UPDATE HUB_GW_ASYNC_FORWARD
			SET status = ?, owner = ?, expireTime = ?, startTime = ?, editTime = ?, editWho = ?,
			    attempt = attempt + 1, currentVersion = currentVersion + 1
			WHERE tenantId = ? AND forwardId = ? AND activeFlag = 'Y'
			  AND (status = ? OR (status = ? AND expireTime < ?))
		`, []interface{}{
			StatusRunning, owner, expire, now, now, owner,
			row.TenantID, row.ForwardID, StatusPending, StatusRunning, now,
		}, true)
		if err != nil {
			return Job{}, false, err
		}
		if n != 1 {
			continue
		}
		timeout := time.Duration(row.TimeoutMs) * time.Millisecond
		if timeout <= 0 {
			timeout = lease
		}
		return Job{
			TenantID:   row.TenantID,
			ForwardID:  row.ForwardID,
			InstanceID: row.InstanceID,
			TraceID:    row.TraceID,
			Owner:      owner,
			Payload:    row.Payload,
			Timeout:    timeout,
			Attempt:    row.Attempt + 1,
		}, true, nil
	}
	return Job{}, false, nil
}

// Finish 按持有节点写回终态。
func (q *dbQueue) Finish(ctx context.Context, tenantID, forwardID, owner, status, lastError string) error {
	if q == nil || q.db == nil {
		return errors.New("异步转发队列不可用")
	}
	if len(lastError) > 500 {
		lastError = lastError[:500]
	}
	now := time.Now()
	_, err := q.db.Exec(ctx, `
		UPDATE HUB_GW_ASYNC_FORWARD
		SET status = ?, lastError = ?, finishTime = ?, editTime = ?, editWho = ?,
		    currentVersion = currentVersion + 1
		WHERE tenantId = ? AND forwardId = ? AND owner = ? AND status = ?
	`, []interface{}{status, lastError, now, now, owner, tenantID, forwardID, owner, StatusRunning}, true)
	return err
}

func claimLimit(db database.Database) string {
	driver := ""
	if db != nil {
		driver = db.GetDriver()
		if reporter, ok := db.(database.SQLCompatibilityReporter); ok && reporter.SQLCompatibility() == "A" {
			driver = "oracle"
		}
	}
	switch driver {
	case "oracle", "oracle11g", "vastbase_oracle", "sqlserver", "mssql":
		return fmt.Sprintf(" OFFSET 0 ROWS FETCH NEXT %d ROWS ONLY", claimBatch)
	default:
		return fmt.Sprintf(" LIMIT %d", claimBatch)
	}
}
