package database

import (
	"context"
	"errors"
	"testing"
)

func TestIsSchemaConflict(t *testing.T) {
	if !IsSchemaConflict(errors.New("ORA-01430: column being added already exists in table")) {
		t.Fatal("ORA-01430 应视为对象已存在")
	}
	if IsSchemaConflict(errors.New("ORA-00942: table or view does not exist")) {
		t.Fatal("表不存在不应视为对象已存在")
	}
	if IsSchemaConflict(nil) {
		t.Fatal("空错误不应视为对象已存在")
	}
}

func TestIsMissingIndex(t *testing.T) {
	if !IsMissingIndex(errors.New("ORA-01418: specified index does not exist")) {
		t.Fatal("ORA-01418 应视为索引已不存在")
	}
	if IsMissingIndex(errors.New("ORA-00942: table or view does not exist")) {
		t.Fatal("表不存在不应视为索引已不存在")
	}
}

func TestInitSQLContext(t *testing.T) {
	if IsInitSQL(context.Background()) {
		t.Fatal("普通上下文不是建库脚本")
	}
	if !IsInitSQL(WithInitSQL(context.Background())) {
		t.Fatal("WithInitSQL 应标记建库脚本")
	}
}
