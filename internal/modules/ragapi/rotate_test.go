package ragapi

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/go-sql-driver/mysql"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"

	"nextrag--git/core/tenant"
	"nextrag--git/pkg/idgen"
)

// TestRotateKeyMySQL 在真实 MySQL 上验证密钥轮换（默认跳过；设 NEXRAG_TEST_DSN 启用）：
//  1. RotateKey 返回新明文（sk- 开头、与旧不同、记录 id 不变）；
//  2. 旧明文立即失效（Authenticate 返回 ErrKeyInvalid），新明文可正常鉴权；
//  3. 名称/作用域/配额/启用状态等元数据保留。
func TestRotateKeyMySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("NEXRAG_TEST_DSN"))
	if dsn == "" {
		t.Skip("set NEXRAG_TEST_DSN to run the MySQL integration test")
	}
	if err := idgen.Init(1); err != nil {
		t.Fatalf("idgen: %v", err)
	}
	const scratch = "nexrag_it_rotate"
	admin, err := sql.Open("mysql", stripDB(dsn))
	if err != nil {
		t.Fatalf("open admin: %v", err)
	}
	defer admin.Close()
	if _, err := admin.Exec("CREATE DATABASE IF NOT EXISTS `" + scratch + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci"); err != nil {
		t.Fatalf("create database: %v", err)
	}
	defer func() { _, _ = admin.Exec("DROP DATABASE IF EXISTS `" + scratch + "`") }()

	db, err := gorm.Open(gormmysql.New(gormmysql.Config{DSN: withDB(dsn, scratch)}), &gorm.Config{})
	if err != nil {
		t.Fatalf("gorm open: %v", err)
	}
	for _, name := range []string{"007_ragapi.sql", "022_ragapi_key_quota.sql"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "business", "mysql", name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for _, stmt := range splitSQL(string(raw)) {
			if err := db.Exec(stmt).Error; err != nil {
				t.Fatalf("migration %s failed: %v\nSQL: %s", name, err, stmt)
			}
		}
	}

	ctx := tenant.With(context.Background(), idgen.ID(1001))
	svc := NewService(db)
	scopes := ScopeChat + "," + ScopeEmbeddings
	created, err := svc.CreateKey(ctx, KeyForm{Name: "k-rotate", Scopes: scopes, Enabled: true, QuotaDaily: 7})
	if err != nil {
		t.Fatalf("create key: %v", err)
	}
	oldPlain := created.Key
	if !strings.HasPrefix(oldPlain, "sk-") {
		t.Fatalf("初始明文应以 sk- 开头: %q", oldPlain)
	}
	if _, _, err := svc.Authenticate(ctx, oldPlain); err != nil {
		t.Fatalf("初始 key 应可鉴权: %v", err)
	}

	rotated, err := svc.RotateKey(ctx, created.ID)
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if !strings.HasPrefix(rotated.Key, "sk-") || rotated.Key == oldPlain {
		t.Fatalf("新明文异常: %q (old=%q)", rotated.Key, oldPlain)
	}
	if rotated.ID != created.ID {
		t.Fatalf("轮换应保持 id 不变: got %s want %s", rotated.ID, created.ID)
	}
	// 旧明文立即失效
	if _, _, err := svc.Authenticate(ctx, oldPlain); !errors.Is(err, ErrKeyInvalid) {
		t.Fatalf("旧 key 应失效(ErrKeyInvalid), got %v", err)
	}
	// 新明文可鉴权且元数据保留
	got, _, err := svc.Authenticate(ctx, rotated.Key)
	if err != nil {
		t.Fatalf("新 key 应可鉴权: %v", err)
	}
	if got.Name != "k-rotate" || got.Scopes != scopes || got.QuotaDaily != 7 || !got.Enabled {
		t.Fatalf("元数据未保留: name=%q scopes=%q quota=%d enabled=%v", got.Name, got.Scopes, got.QuotaDaily, got.Enabled)
	}
	if rotated.KeyPrefix != keyPrefixOf(rotated.Key) {
		t.Fatalf("keyPrefix 与新明文不符: %q", rotated.KeyPrefix)
	}
}
