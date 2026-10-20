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

	"nextrag--git/core/database"
	"nextrag--git/core/tenant"
	"nextrag--git/internal/ragusage"
	"nextrag--git/pkg/idgen"
)

// TestKeyUsedToday 覆盖「跨天重置」这一纯逻辑：used_day 不是当天即视为 0。
func TestKeyUsedToday(t *testing.T) {
	const today = "2026-10-20"
	if r, k := keyUsedToday(nil, today); r != 0 || k != 0 {
		t.Fatalf("nil key => (%d,%d), want (0,0)", r, k)
	}
	fresh := &APIKey{}
	if r, k := keyUsedToday(fresh, today); r != 0 || k != 0 {
		t.Fatalf("empty used_day => (%d,%d), want (0,0)", r, k)
	}
	stale := &APIKey{UsedDay: "2026-10-19", UsedRequests: 9, UsedTokens: 99}
	if r, k := keyUsedToday(stale, today); r != 0 || k != 0 {
		t.Fatalf("stale used_day => (%d,%d), want (0,0)", r, k)
	}
	same := &APIKey{UsedDay: today, UsedRequests: 3, UsedTokens: 42}
	if r, k := keyUsedToday(same, today); r != 3 || k != 42 {
		t.Fatalf("same day => (%d,%d), want (3,42)", r, k)
	}
}

// TestQuotaSemanticsMySQL 在真实 MySQL 上验证单 key 配额语义（默认跳过；设 NEXRAG_TEST_DSN 启用）：
//  1. 新建 key 即使租户当日已有大量用量也不被误伤（此前用租户汇总卡单 key 的 bug 回归）
//  2. quotaDaily=2 时第 1/2 次放行、第 3 次拒绝，且 key 行计数正确累加
//  3. 跨天自动重置（used_day 变为旧日期后视为 0，再记录从 1 起算）
//  4. biz_rag_quota scope=key 只作用于目标 key；scope=tenant 用租户汇总
func TestQuotaSemanticsMySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("NEXRAG_TEST_DSN"))
	if dsn == "" {
		t.Skip("set NEXRAG_TEST_DSN to run the MySQL integration test")
	}
	if err := idgen.Init(1); err != nil {
		t.Fatalf("idgen: %v", err)
	}
	const scratch = "nexrag_it_quota"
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
	for _, name := range []string{"007_ragapi.sql", "012_ragusage.sql", "022_ragapi_key_quota.sql", "025_ragapi_user_usage.sql"} {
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

	const tenantID = idgen.ID(1001)
	ctx := tenant.With(context.Background(), tenantID)
	svc := NewService(db)
	today := nowUTC().Format("2006-01-02")

	newKey := func(id int64, quota int) APIKey {
		m := APIKey{
			TenantModel: database.TenantModel{PlatformModel: database.PlatformModel{ID: idgen.ID(id)}, TenantID: tenantID},
			Name:        "k" + idgen.ID(id).String(),
			KeyHash:     "hash" + idgen.ID(id).String(),
			Scopes:      "chat",
			Enabled:     true,
			QuotaDaily:  quota,
		}
		if err := db.Create(&m).Error; err != nil {
			t.Fatalf("create key: %v", err)
		}
		return m
	}
	reload := func(id idgen.ID) APIKey {
		var m APIKey
		if err := db.Where("id = ?", int64(id)).Take(&m).Error; err != nil {
			t.Fatalf("reload key: %v", err)
		}
		return m
	}

	// 租户当日已有 500 次用量（模拟历史流量）
	if err := ragusage.Record(ctx, db, ragusage.Usage{Source: "api", Model: "m", Requests: 500, Day: today}); err != nil {
		t.Fatalf("seed tenant usage: %v", err)
	}

	// ① 新 key（quotaDaily=2）不应被租户历史用量误伤
	k1 := newKey(910001, 2)
	if err := svc.checkQuota(ctx, &k1, ""); err != nil {
		t.Fatalf("[regression] 新 key 被租户历史用量误伤: %v", err)
	}
	// ② 第 1、2 次放行，第 3 次拒绝
	svc.recordUsage(ctx, &k1, "", "m", 10, 5)
	got := reload(k1.ID)
	if got.UsedDay != today || got.UsedRequests != 1 || got.UsedTokens != 15 {
		t.Fatalf("计数错误: used_day=%q used_requests=%d used_tokens=%d, want %q/1/15", got.UsedDay, got.UsedRequests, got.UsedTokens, today)
	}
	if err := svc.checkQuota(ctx, &got, ""); err != nil {
		t.Fatalf("第 2 次应放行: %v", err)
	}
	svc.recordUsage(ctx, &got, "", "m", 1, 1)
	got = reload(k1.ID)
	if err := svc.checkQuota(ctx, &got, ""); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("第 3 次应被拒（quotaDaily=2），got %v", err)
	}
	// ③ 跨天重置：把 used_day 改成旧日期后视为 0
	if err := db.Model(&APIKey{}).Where("id = ?", int64(k1.ID)).UpdateColumn("used_day", "2000-01-01").Error; err != nil {
		t.Fatalf("reset used_day: %v", err)
	}
	got = reload(k1.ID)
	if err := svc.checkQuota(ctx, &got, ""); err != nil {
		t.Fatalf("跨天应放行: %v", err)
	}
	svc.recordUsage(ctx, &got, "", "m", 2, 0)
	got = reload(k1.ID)
	if got.UsedDay != today || got.UsedRequests != 1 || got.UsedTokens != 2 {
		t.Fatalf("跨天重置后应从 1 起算: used_day=%q used_requests=%d used_tokens=%d", got.UsedDay, got.UsedRequests, got.UsedTokens)
	}

	// ④ scope=key 的 biz_rag_quota 只作用于目标 key
	keyQuota := Quota{TenantModel: database.TenantModel{PlatformModel: database.PlatformModel{ID: idgen.ID(920001)}, TenantID: tenantID},
		Scope: ScopeKey, RefID: k1.ID.String(), DailyRequests: 1, Enabled: true}
	if err := db.Create(&keyQuota).Error; err != nil {
		t.Fatalf("create key quota: %v", err)
	}
	if err := svc.checkQuota(ctx, &got, ""); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("目标 key 已达 scope=key 上限应被拒, got %v", err)
	}
	k2 := newKey(910002, 0)
	if err := svc.checkQuota(ctx, &k2, ""); err != nil {
		t.Fatalf("非目标 key 不应受影响: %v", err)
	}
	// ⑤ scope=tenant 用租户汇总（种子 500 次 > 上限 100）
	if err := db.Where("id = ?", int64(keyQuota.ID)).Delete(&Quota{}).Error; err != nil {
		t.Fatalf("delete key quota: %v", err)
	}
	tenantQuota := Quota{TenantModel: database.TenantModel{PlatformModel: database.PlatformModel{ID: idgen.ID(920002)}, TenantID: tenantID},
		Scope: ScopeTenant, DailyRequests: 100, Enabled: true}
	if err := db.Create(&tenantQuota).Error; err != nil {
		t.Fatalf("create tenant quota: %v", err)
	}
	if err := svc.checkQuota(ctx, &k2, ""); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("租户汇总超限应被拒, got %v", err)
	}

	// ⑥ scope=user 只作用于目标 user：第 1 次放行、第 2 次拒绝；不同 user 不受影响
	if err := db.Where("id = ?", int64(tenantQuota.ID)).Delete(&Quota{}).Error; err != nil {
		t.Fatalf("delete tenant quota: %v", err)
	}
	const userRef = "u-1001"
	userQuota := Quota{TenantModel: database.TenantModel{PlatformModel: database.PlatformModel{ID: idgen.ID(920003)}, TenantID: tenantID},
		Scope: ScopeUser, RefID: userRef, DailyRequests: 1, Enabled: true}
	if err := db.Create(&userQuota).Error; err != nil {
		t.Fatalf("create user quota: %v", err)
	}
	// 请求未带 user → 不参与 user 维度，放行
	if err := svc.checkQuota(ctx, &k2, ""); err != nil {
		t.Fatalf("userRef 为空应跳过 user 维度: %v", err)
	}
	// 目标 user 首次调用（尚无当日计数）应在配额内
	if err := svc.checkQuota(ctx, &k2, userRef); err != nil {
		t.Fatalf("user 首次调用应在配额内: %v", err)
	}
	// 记录一次后，同一 user 第二次应被拒（dailyRequests=1）
	svc.recordUsage(ctx, &k2, userRef, "m", 3, 1)
	if err := svc.checkQuota(ctx, &k2, userRef); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("user 第二次应被拒（dailyRequests=1），got %v", err)
	}
	// 不同 user 不受影响
	if err := svc.checkQuota(ctx, &k2, "u-other"); err != nil {
		t.Fatalf("不同 user 不应受影响: %v", err)
	}
	// 计数应落在 biz_rag_user_usage（tokens = prompt + completion = 4）
	var uu UserUsage
	if err := db.Where("day = ? AND user_ref = ?", today, userRef).Take(&uu).Error; err != nil {
		t.Fatalf("read biz_rag_user_usage: %v", err)
	}
	if uu.Requests != 1 || uu.Tokens != 4 {
		t.Fatalf("user usage 计数错误: requests=%d tokens=%d, want 1/4", uu.Requests, uu.Tokens)
	}
}

// ---- 测试用 DSN/SQL 辅助（与 ragengine 集成测试同口径，测试内自建自删临时库）----

func stripDB(dsn string) string {
	i := strings.LastIndex(dsn, "/")
	if i < 0 {
		return dsn
	}
	rest := dsn[i+1:]
	if q := strings.Index(rest, "?"); q >= 0 {
		rest = rest[:q]
	}
	if rest == "" {
		return dsn
	}
	return dsn[:i+1]
}

func withDB(dsn, name string) string {
	base := stripDB(dsn)
	q := ""
	if i := strings.Index(dsn, "?"); i >= 0 {
		q = dsn[i:]
	}
	if !strings.Contains(q, "parseTime") {
		if q == "" {
			q = "?parseTime=true&loc=Local"
		} else {
			q += "&parseTime=true&loc=Local"
		}
	}
	return base + name + q
}

func splitSQL(text string) []string {
	var out []string
	for _, part := range strings.Split(text, ";") {
		kept := make([]string, 0, 4)
		for _, line := range strings.Split(part, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "--") {
				continue
			}
			kept = append(kept, line)
		}
		if s := strings.TrimSpace(strings.Join(kept, "\n")); s != "" {
			out = append(out, s)
		}
	}
	return out
}
