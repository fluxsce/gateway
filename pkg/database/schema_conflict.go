package database

import (
	"context"
	"strings"
)

type initSQLContextKey struct{}

// schemaConflictMarkers 初始化时对象或种子数据已经在库里的典型报错。
var schemaConflictMarkers = []string{
	"already exists",
	"已经存在",
	"duplicate entry",
	"duplicate column",
	"duplicate key",
	"multiple primary key",
	"unique constraint failed",
	"unique constraint violated",
	"ora-00955",
	"ora-01430",
	"ora-01408",
	"ora-00001",
	"ora-02260",
	"ora-02261",
	"ora-02264",
	"ora-02275",
	"there is already an object named",
	"violation of primary key",
	"violation of unique key",
	"cannot insert duplicate key",
	"column names in each table must be unique",
}

// missingIndexMarkers 删除索引时索引已经不在。
var missingIndexMarkers = []string{
	"ora-01418",
	"specified index does not exist",
	"check that column/key exists",
	"can't drop",
}

// WithInitSQL 标记当前调用属于启动建库脚本。日志层据此把“对象已存在”降为普通信息。
func WithInitSQL(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, initSQLContextKey{}, true)
}

// IsInitSQL 判断当前调用是否属于启动建库脚本。
func IsInitSQL(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(initSQLContextKey{}).(bool)
	return v
}

// IsSchemaConflict 判断错误是否表示表、列、索引、约束或种子数据已经存在。
func IsSchemaConflict(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, marker := range schemaConflictMarkers {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

// IsMissingIndex 判断错误是否表示要删的索引已经不存在。
func IsMissingIndex(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, marker := range missingIndexMarkers {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}
