package entity

import (
	"path/filepath"
	"sync"
	"testing"

	"gorm.io/driver/mysql"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestMySQLIndexedStrings(t *testing.T) {
	// w7-cd-artifact-online.sql 中的单列唯一索引必须保留原名。
	// 两个 Registry 复合索引还包括 deleted_at，不能把其中一列设为唯一。
	dialect := mysql.New(mysql.Config{})
	var cache sync.Map
	for _, tc := range []struct {
		model       any
		column      string
		columnType  string
		uniqueIndex string
	}{
		{&Formula{}, "name", "varchar(64)", "name"},
		{&W7panelUser{}, "w7panel_username", "varchar(255)", "w7panel_username"},
		{&RegistryUser{}, "username", "varchar(255)", "username"},
		{&RegistryNamespace{}, "name", "varchar(255)", ""},
		{&RegistryRepository{}, "name", "varchar(255)", ""},
		{&RegistryRepository{}, "namespace", "varchar(128)", ""},
	} {
		s, err := schema.Parse(tc.model, &cache, schema.NamingStrategy{})
		if err != nil {
			t.Fatal(err)
		}
		s.ParseIndexes()
		field := s.FieldsByDBName[tc.column]
		if field == nil {
			t.Fatalf("missing %s.%s", s.Table, tc.column)
		}
		if got := dialect.DataTypeOf(field); got != tc.columnType || !field.NotNull {
			t.Errorf("%s.%s: got %s (not null=%t), want %s NOT NULL", s.Table, tc.column, got, field.NotNull, tc.columnType)
		}
		if field.Unique || field.UniqueIndex != tc.uniqueIndex {
			t.Errorf("%s.%s: unique=%t, uniqueIndex=%q, want only uniqueIndex=%q", s.Table, tc.column, field.Unique, field.UniqueIndex, tc.uniqueIndex)
		}
	}
}

func TestMySQLTimestampDefaults(t *testing.T) {
	// MySQL 要求 DATETIME 与 CURRENT_TIMESTAMP 的小数秒精度一致。
	precision := 3
	dialect := mysql.New(mysql.Config{DefaultDatetimePrecision: &precision})
	var cache sync.Map
	for _, model := range []any{
		&Version{}, &RegistryNamespace{}, &RegistryUser{}, &RegistryUserPermission{},
		&RegistryRepository{}, &RegistryRepositoryTag{}, &RegistryRepositoryDeployRule{},
		&RegistryRepositoryDeployRuleMatchLog{},
	} {
		s, err := schema.Parse(model, &cache, schema.NamingStrategy{})
		if err != nil {
			t.Fatal(err)
		}
		column := "created_at"
		if s.Table == TableNameRegistryRepositoryTag {
			column = "creared_at"
		}
		field := s.FieldsByDBName[column]
		if field == nil {
			t.Fatalf("missing %s.%s", s.Table, column)
		}
		if got := dialect.DataTypeOf(field); got != "datetime" || field.DefaultValue != "CURRENT_TIMESTAMP" {
			t.Errorf("%s.%s: got %s DEFAULT %s, want datetime DEFAULT CURRENT_TIMESTAMP", s.Table, column, got, field.DefaultValue)
		}
	}
}

func TestSQLiteIndexMigration(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "migration.db")), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })

	// SQLite 索引名在整个库内共享，重复迁移多个含 name 列的表不能冲突。
	for range 2 {
		if err := db.AutoMigrate(&Formula{}, &W7panelUser{}, &RegistryUser{}, &RegistryNamespace{}, &RegistryRepository{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		model any
		index string
	}{
		{&Formula{}, "name"},
		{&W7panelUser{}, "w7panel_username"},
		{&RegistryUser{}, "username"},
	} {
		if !db.Migrator().HasIndex(tc.model, tc.index) {
			t.Errorf("%T: missing index %s", tc.model, tc.index)
		}
	}
}
