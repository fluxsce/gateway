package retention

import (
	"fmt"
	"strings"
	"unicode"

	"gateway/pkg/database/sqlutils"
)

const (
	deleteBatchSize  = 2000
	maxDeleteBatches = 50
)

// limitedDelete 按库类型生成限制条数的 DELETE，走 sqlutils.BuildLimitedDeleteQuery。
// 不用主键 IN 列表，避免 Oracle 1000 项上限和占位符膨胀。
func limitedDelete(dbType sqlutils.DatabaseType, table, timeCol string, tenantId string, before interface{}, extraWhere string, extraArgs []interface{}) (string, []interface{}, error) {
	if !validTimeCol(timeCol) {
		return "", nil, fmt.Errorf("invalid time column")
	}
	if strings.ContainsAny(extraWhere, ";") {
		return "", nil, fmt.Errorf("invalid extra where")
	}
	where := "tenantId = ? AND " + timeCol + " < ?"
	args := []interface{}{tenantId, before}
	if extraWhere != "" {
		where += " AND " + extraWhere
		args = append(args, extraArgs...)
	}
	return sqlutils.BuildLimitedDeleteQuery(dbType, table, where, args, deleteBatchSize)
}

func validTimeCol(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}
