package db

import (
	"strings"

	"gateway/pkg/database"
)

// dropMissingIndexMarkers MySQL 1091：DROP INDEX 时索引已经不存在。
// 错误原文形如 Can't DROP '...'; check that column/key exists。
// 删列、删约束会带同一错误号，不能只凭 1091 跳过，必须同时是删索引语句。
var dropMissingIndexMarkers = []string{
	"can't drop",
	"check that column/key exists",
}

// isAlreadyPresentError 表、列、索引、约束或种子数据已经存在。
func isAlreadyPresentError(err error) bool {
	return database.IsSchemaConflict(err)
}

// isDropMissingIndexError 本条是删索引，且 MySQL 返回 1091（索引已不存在）。
// 初始化执行到这条语句时跳过，不记失败、不再重跑。
func isDropMissingIndexError(stmt string, err error) bool {
	if err == nil || !isDropIndexStatement(stmt) {
		return false
	}
	msg := strings.ToLower(err.Error())
	if !strings.Contains(msg, "1091") {
		return false
	}
	return containsAny(msg, dropMissingIndexMarkers)
}

func containsAny(msg string, markers []string) bool {
	for _, marker := range markers {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

// isDropIndexStatement 语句是在删索引。MySQL 里 DROP KEY 与 DROP INDEX 同义。
func isDropIndexStatement(stmt string) bool {
	s := strings.ToLower(strings.Join(strings.Fields(stmt), " "))
	s = strings.TrimSuffix(s, ";")
	return strings.Contains(s, " drop index ") || strings.HasPrefix(s, "drop index ") ||
		strings.Contains(s, " drop key ") || strings.HasPrefix(s, "drop key ")
}
