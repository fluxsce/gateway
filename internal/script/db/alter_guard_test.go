package db

import "testing"

func TestParseAlterAddColumn(t *testing.T) {
	cases := []struct {
		stmt   string
		table  string
		column string
		ok     bool
	}{
		{"ALTER TABLE HUB_USER ADD mustChangePwd CHAR(1) DEFAULT 'N' NOT NULL", "HUB_USER", "mustChangePwd", true},
		{"ALTER TABLE HUB_TUNNEL_CLIENT ADD tlsCaFile VARCHAR2(255);", "HUB_TUNNEL_CLIENT", "tlsCaFile", true},
		{"ALTER TABLE `HUB_USER` ADD COLUMN `mustChangePwd` VARCHAR(1) NOT NULL DEFAULT 'N'", "HUB_USER", "mustChangePwd", true},
		{"ALTER TABLE HUB_GW_STATIC_HOST_CONFIG ADD COLUMN enableGzip TEXT NOT NULL DEFAULT 'N'", "HUB_GW_STATIC_HOST_CONFIG", "enableGzip", true},
		{"IF COL_LENGTH(N'dbo.HUB_USER', N'mustChangePwd') IS NULL\nALTER TABLE HUB_USER ADD mustChangePwd NVARCHAR(1) NOT NULL DEFAULT N'N'", "HUB_USER", "mustChangePwd", true},
		{"ALTER TABLE dbo.HUB_TUNNEL_CLIENT ADD tlsCaFile NVARCHAR(255) NULL", "HUB_TUNNEL_CLIENT", "tlsCaFile", true},
		{"ALTER TABLE HUB_GW_ROUTE_CONFIG ADD INDEX IDX_GW_ROUTE_SERVICE (serviceDefinitionId)", "", "", false},
		{"ALTER TABLE HUB_AUTH_RESOURCE ADD CONSTRAINT UK_AUTH_RES_CODE UNIQUE (tenantId, resourceCode)", "", "", false},
		{"ALTER TABLE HUB_GW_ACCESS_LOG MODIFY serviceDefinitionId VARCHAR2(1000)", "", "", false},
		{"CREATE TABLE HUB_USER (userId VARCHAR2(32))", "", "", false},
	}
	for _, tc := range cases {
		table, column, ok := parseAlterAddColumn(tc.stmt)
		if ok != tc.ok || table != tc.table || column != tc.column {
			t.Fatalf("parseAlterAddColumn(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.stmt, table, column, ok, tc.table, tc.column, tc.ok)
		}
	}
}

func TestParseCreateAndDrop(t *testing.T) {
	if name, ok := parseCreateTable("CREATE TABLE HUB_USER (userId VARCHAR2(32))"); !ok || name != "HUB_USER" {
		t.Fatalf("parseCreateTable oracle = (%q, %v)", name, ok)
	}
	if name, ok := parseCreateTable("CREATE TABLE IF NOT EXISTS HUB_USER (userId TEXT)"); !ok || name != "HUB_USER" {
		t.Fatalf("parseCreateTable sqlite = (%q, %v)", name, ok)
	}
	if name, ok := parseCreateTable("IF OBJECT_ID(N'dbo.HUB_USER', N'U') IS NULL\nCREATE TABLE HUB_USER (userId NVARCHAR(32))"); !ok || name != "HUB_USER" {
		t.Fatalf("parseCreateTable sqlserver = (%q, %v)", name, ok)
	}
	if name, ok := parseCreateIndex("CREATE UNIQUE INDEX IDX_SRVINFO_HOST ON HUB_METRIC_SERVER_INFO(hostname)"); !ok || name != "IDX_SRVINFO_HOST" {
		t.Fatalf("parseCreateIndex = (%q, %v)", name, ok)
	}
	if name, ok := parseDropIndex("DROP INDEX IDX_SRVINFO_HOST"); !ok || name != "IDX_SRVINFO_HOST" {
		t.Fatalf("parseDropIndex oracle = (%q, %v)", name, ok)
	}
	if name, ok := parseDropIndex("ALTER TABLE `HUB_GW_ROUTE_CONFIG` DROP INDEX `IDX_GW_ROUTE_SERVICE`"); !ok || name != "IDX_GW_ROUTE_SERVICE" {
		t.Fatalf("parseDropIndex mysql = (%q, %v)", name, ok)
	}
	if name, ok := parseDropIndex("DROP INDEX IDX_GW_ROUTE_SERVICE ON HUB_GW_ROUTE_CONFIG"); !ok || name != "IDX_GW_ROUTE_SERVICE" {
		t.Fatalf("parseDropIndex sqlserver = (%q, %v)", name, ok)
	}
	if name, ok := parseAlterAddIndex("ALTER TABLE `HUB_GW_ROUTE_CONFIG` ADD INDEX `IDX_GW_ROUTE_SERVICE` (`serviceDefinitionId`(255))"); !ok || name != "IDX_GW_ROUTE_SERVICE" {
		t.Fatalf("parseAlterAddIndex = (%q, %v)", name, ok)
	}
}
