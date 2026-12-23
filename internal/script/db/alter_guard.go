package db

import (
	"context"
	"regexp"
	"strings"

	"gateway/pkg/database"
	"gateway/pkg/database/dbtypes"
)

// identPattern 匹配未限定或 schema.table 形式的标识符，允许常见引用符。
const identPattern = `(?:[` + "`" + `"\[]?[A-Za-z_][A-Za-z0-9_]*[` + "`" + `"\]]?\.)?[` + "`" + `"\[]?([A-Za-z_][A-Za-z0-9_]*)[` + "`" + `"\]]?`

var (
	alterAddColumnPattern = regexp.MustCompile(`(?is)ALTER\s+TABLE\s+` + identPattern + `\s+ADD\s+(?:COLUMN\s+)?[` + "`" + `"\[]?([A-Za-z_][A-Za-z0-9_]*)`)
	createTablePattern    = regexp.MustCompile(`(?is)CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?` + identPattern)
	createIndexPattern    = regexp.MustCompile(`(?is)CREATE\s+(?:UNIQUE\s+)?INDEX\s+(?:IF\s+NOT\s+EXISTS\s+)?` + identPattern)
	alterAddIndexPattern  = regexp.MustCompile(`(?is)ALTER\s+TABLE\s+` + identPattern + `\s+ADD\s+(?:UNIQUE\s+)?(?:INDEX|KEY)\s+` + identPattern)
	dropIndexPattern      = regexp.MustCompile(`(?is)(?:DROP\s+INDEX\s+(?:IF\s+EXISTS\s+)?` + identPattern + `|ALTER\s+TABLE\s+` + identPattern + `\s+DROP\s+(?:INDEX|KEY)\s+` + identPattern + `)`)
)

// addColumnReserved 这些词出现在 ADD 后面时不是列名。
var addColumnReserved = map[string]struct{}{
	"CONSTRAINT": {},
	"INDEX":      {},
	"KEY":        {},
	"PRIMARY":    {},
	"UNIQUE":     {},
	"FOREIGN":    {},
	"CHECK":      {},
}

// countResult 承接 COUNT(*) 查询。
type countResult struct {
	Cnt int `db:"cnt"`
}

// parseAlterAddColumn 从补列语句里取出表名和列名。
// 语句前面可以带 SQL Server 的 IF COL_LENGTH 判断。
func parseAlterAddColumn(stmt string) (table, column string, ok bool) {
	m := alterAddColumnPattern.FindStringSubmatch(stmt)
	if m == nil {
		return "", "", false
	}
	table = m[1]
	column = m[2]
	if _, reserved := addColumnReserved[strings.ToUpper(column)]; reserved {
		return "", "", false
	}
	return table, column, true
}

// parseCreateTable 取出建表语句中的表名。
func parseCreateTable(stmt string) (string, bool) {
	m := createTablePattern.FindStringSubmatch(stmt)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// parseCreateIndex 取出建索引语句中的索引名。
func parseCreateIndex(stmt string) (string, bool) {
	m := createIndexPattern.FindStringSubmatch(stmt)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// parseAlterAddIndex 取出补索引语句中的索引名。
func parseAlterAddIndex(stmt string) (string, bool) {
	m := alterAddIndexPattern.FindStringSubmatch(stmt)
	if m == nil {
		return "", false
	}
	return m[2], true
}

// parseDropIndex 取出删索引语句中的索引名。
// ALTER TABLE ... DROP INDEX 时第一个标识符是表名，索引名在后面。
func parseDropIndex(stmt string) (string, bool) {
	m := dropIndexPattern.FindStringSubmatch(stmt)
	if m == nil {
		return "", false
	}
	if m[1] != "" {
		return m[1], true
	}
	if len(m) > 3 && m[3] != "" {
		return m[3], true
	}
	return "", false
}

// skipExistingDDL 启动脚本遇到已经存在的表、索引、列时直接跳过，避免先执行再报错。
// 删索引时如果索引已经不在，同样跳过。查库失败则返回 false，交给后续执行判断。
func skipExistingDDL(ctx context.Context, conn database.Database, driver, stmt string) (bool, string) {
	if conn == nil {
		return false, ""
	}
	if table, column, ok := parseAlterAddColumn(stmt); ok {
		exists, err := columnExists(ctx, conn, driver, table, column)
		if err == nil && exists {
			return true, "column already exists"
		}
		return false, ""
	}
	if table, ok := parseCreateTable(stmt); ok {
		exists, err := tableExists(ctx, conn, driver, table)
		if err == nil && exists {
			return true, "table already exists"
		}
		return false, ""
	}
	if index, ok := parseCreateIndex(stmt); ok {
		exists, err := indexExists(ctx, conn, driver, index)
		if err == nil && exists {
			return true, "index already exists"
		}
		return false, ""
	}
	if index, ok := parseAlterAddIndex(stmt); ok {
		exists, err := indexExists(ctx, conn, driver, index)
		if err == nil && exists {
			return true, "index already exists"
		}
		return false, ""
	}
	if index, ok := parseDropIndex(stmt); ok {
		exists, err := indexExists(ctx, conn, driver, index)
		if err == nil && !exists {
			return true, "index already missing"
		}
		return false, ""
	}
	return false, ""
}

// columnExists 判断当前库里指定表是否已有该列。
func columnExists(ctx context.Context, conn database.Database, driver, table, column string) (bool, error) {
	query, args, ok := columnExistsQuery(driver, table, column)
	if !ok {
		return false, nil
	}
	return queryCount(ctx, conn, query, args)
}

// tableExists 判断当前库里是否已有该表。
func tableExists(ctx context.Context, conn database.Database, driver, table string) (bool, error) {
	query, args, ok := tableExistsQuery(driver, table)
	if !ok {
		return false, nil
	}
	return queryCount(ctx, conn, query, args)
}

// indexExists 判断当前库里是否已有该索引。
func indexExists(ctx context.Context, conn database.Database, driver, index string) (bool, error) {
	query, args, ok := indexExistsQuery(driver, index)
	if !ok {
		return false, nil
	}
	return queryCount(ctx, conn, query, args)
}

func queryCount(ctx context.Context, conn database.Database, query string, args []interface{}) (bool, error) {
	var row countResult
	if err := conn.QueryOne(ctx, &row, query, args, true); err != nil {
		return false, err
	}
	return row.Cnt > 0, nil
}

func columnExistsQuery(driver, table, column string) (string, []interface{}, bool) {
	switch driver {
	case dbtypes.DriverOracle, dbtypes.DriverOracle11g, dbtypes.DriverVastbaseOracle:
		return "SELECT COUNT(*) AS cnt FROM USER_TAB_COLUMNS WHERE TABLE_NAME = ? AND COLUMN_NAME = ?",
			[]interface{}{strings.ToUpper(table), strings.ToUpper(column)}, true
	case dbtypes.DriverMySQL:
		return "SELECT COUNT(*) AS cnt FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?",
			[]interface{}{table, column}, true
	case dbtypes.DriverSQLServer, "mssql":
		return "SELECT COUNT(*) AS cnt FROM sys.columns c INNER JOIN sys.tables t ON c.object_id = t.object_id WHERE t.name = ? AND c.name = ?",
			[]interface{}{table, column}, true
	case dbtypes.DriverSQLite:
		return "SELECT COUNT(*) AS cnt FROM pragma_table_info(?) WHERE name = ?",
			[]interface{}{table, column}, true
	case dbtypes.DriverVastbase:
		return "SELECT COUNT(*) AS cnt FROM information_schema.columns WHERE table_schema = current_schema() AND lower(table_name) = lower(?) AND lower(column_name) = lower(?)",
			[]interface{}{table, column}, true
	default:
		return "", nil, false
	}
}

func tableExistsQuery(driver, table string) (string, []interface{}, bool) {
	switch driver {
	case dbtypes.DriverOracle, dbtypes.DriverOracle11g, dbtypes.DriverVastbaseOracle:
		return "SELECT COUNT(*) AS cnt FROM USER_TABLES WHERE TABLE_NAME = ?",
			[]interface{}{strings.ToUpper(table)}, true
	case dbtypes.DriverMySQL:
		return "SELECT COUNT(*) AS cnt FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?",
			[]interface{}{table}, true
	case dbtypes.DriverSQLServer, "mssql":
		return "SELECT COUNT(*) AS cnt FROM sys.tables WHERE name = ?",
			[]interface{}{table}, true
	case dbtypes.DriverSQLite:
		return "SELECT COUNT(*) AS cnt FROM sqlite_master WHERE type = 'table' AND name = ?",
			[]interface{}{table}, true
	case dbtypes.DriverVastbase:
		return "SELECT COUNT(*) AS cnt FROM information_schema.tables WHERE table_schema = current_schema() AND lower(table_name) = lower(?)",
			[]interface{}{table}, true
	default:
		return "", nil, false
	}
}

func indexExistsQuery(driver, index string) (string, []interface{}, bool) {
	switch driver {
	case dbtypes.DriverOracle, dbtypes.DriverOracle11g, dbtypes.DriverVastbaseOracle:
		return "SELECT COUNT(*) AS cnt FROM USER_INDEXES WHERE INDEX_NAME = ?",
			[]interface{}{strings.ToUpper(index)}, true
	case dbtypes.DriverMySQL:
		return "SELECT COUNT(*) AS cnt FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = DATABASE() AND INDEX_NAME = ?",
			[]interface{}{index}, true
	case dbtypes.DriverSQLServer, "mssql":
		return "SELECT COUNT(*) AS cnt FROM sys.indexes WHERE name = ?",
			[]interface{}{index}, true
	case dbtypes.DriverSQLite:
		return "SELECT COUNT(*) AS cnt FROM sqlite_master WHERE type = 'index' AND name = ?",
			[]interface{}{index}, true
	case dbtypes.DriverVastbase:
		return "SELECT COUNT(*) AS cnt FROM pg_indexes WHERE schemaname = current_schema() AND lower(indexname) = lower(?)",
			[]interface{}{index}, true
	default:
		return "", nil, false
	}
}
