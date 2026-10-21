package ragmemory

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"

	"nextrag--git/core/database"
	"nextrag--git/core/tenant"
	"nextrag--git/pkg/idgen"
)

func mk(id int64, content string, updated time.Time) Memory {
	m := Memory{
		TenantModel: database.TenantModel{PlatformModel: database.PlatformModel{ID: idgen.ID(id)}},
		Content:     content,
	}
	m.UpdatedAt = updated // 提升字段不能进复合字面量（赋值可以）
	return m
}

// TestNormalizeAndHash：去重键对「大小写 / 多余空白」不敏感（同一内容只记一条）。
func TestNormalizeAndHash(t *testing.T) {
	if got := Normalize("  张三   是\tCEO  "); got != "张三 是 CEO" {
		t.Fatalf("Normalize = %q", got)
	}
	if ContentHash("我叫 张三") != ContentHash("  我叫   张三 ") {
		t.Fatal("空白差异不应改变 contentHash")
	}
	if ContentHash("Abc") != ContentHash("abc") {
		t.Fatal("大小写差异不应改变 contentHash")
	}
	if ContentHash("a") == ContentHash("b") {
		t.Fatal("不同内容不应同 hash")
	}
}

// TestIsRememberCommand：命中触发前缀并剥离；空 body / 非指令不命中。
func TestIsRememberCommand(t *testing.T) {
	for _, tc := range []struct {
		in, want string
		ok       bool
	}{
		{"记住：我叫张三", "我叫张三", true},
		{"记住: 项目代号是 Neptune", "项目代号是 Neptune", true},
		{"请记住 我偏好中文回答", "我偏好中文回答", true},
		{"记一下，我的邮箱是 a@b.com", "我的邮箱是 a@b.com", true},
		{"记住", "", false},
		{"记住：", "", false},
		{"你好，帮我查一下报销流程", "", false},
		{"", "", false},
	} {
		got, ok := IsRememberCommand(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("IsRememberCommand(%q) = (%q,%v), want (%q,%v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
	// 超长内容应被截断到上限。
	long := "记住：" + strings.Repeat("字", maxContentRunes+50)
	got, ok := IsRememberCommand(long)
	if !ok || len([]rune(got)) != maxContentRunes {
		t.Fatalf("超长应截断到 %d, got %d (ok=%v)", maxContentRunes, len([]rune(got)), ok)
	}
}

// TestRankMemories：按相关性排序、只留正分、TopK 截断、同分按更新时间。
func TestRankMemories(t *testing.T) {
	now := time.Now()
	items := []Memory{
		mk(1, "公司报销流程需要走 OA 审批", now.Add(-3*time.Hour)),
		mk(2, "我叫张三，负责采购", now.Add(-2*time.Hour)),
		mk(3, "报销单每月 25 号前提交", now.Add(-time.Hour)),
		mk(4, "无关内容：今天的天气", now),
	}
	got := rankMemories(items, "报销流程怎么走", 2)
	if len(got) != 2 {
		t.Fatalf("want 2, got %d (%+v)", len(got), got)
	}
	for _, m := range got {
		if !strings.Contains(m.Content, "报销") {
			t.Fatalf("无关记忆不应入选: %q", m.Content)
		}
	}
	if got[0].Content != "报销单每月 25 号前提交" && got[0].Content != "公司报销流程需要走 OA 审批" {
		t.Fatalf("首选应为最相关: %q", got[0].Content)
	}
	// 完全无关 -> 空。
	if r := rankMemories(items, "量子纠缠", 3); len(r) != 0 {
		t.Fatalf("无关查询应为空, got %+v", r)
	}
	// topK<=0 视为不截断。
	if r := rankMemories(items, "报销", 0); len(r) == 0 {
		t.Fatal("topK<=0 不应截断为 0")
	}
}

// TestRankMemoriesSameScoreByUpdatedAt：同分时按更新时间降序（新的优先）。
func TestRankMemoriesSameScoreByUpdatedAt(t *testing.T) {
	old := mk(1, "报销流程 A", time.Now().Add(-48*time.Hour))
	next := mk(2, "报销流程 A", time.Now())
	got := rankMemories([]Memory{old, next}, "报销流程 A", 2)
	if len(got) != 2 || got[0].ID != next.ID {
		t.Fatalf("同分应新的优先: %+v", got)
	}
}

// TestRememberRecallForgetMySQL 在真实 MySQL 上验证建表（030 迁移）与长期记忆的写 / 召回 / 删链路（默认跳过；设 NEXRAG_TEST_DSN 启用）。
func TestRememberRecallForgetMySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("NEXRAG_TEST_DSN"))
	if dsn == "" {
		t.Skip("set NEXRAG_TEST_DSN to run the MySQL integration test")
	}
	if err := idgen.Init(1); err != nil {
		t.Fatalf("idgen: %v", err)
	}
	const scratch = "nexrag_it_memory"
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
	raw, err := os.ReadFile(filepath.Join("..", "..", "migrations", "business", "mysql", "030_ragmemory.sql"))
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	for _, stmt := range splitSQL(string(raw)) {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("migration 030 failed: %v\nSQL: %s", err, stmt)
		}
	}

	ctx := tenant.With(context.Background(), idgen.ID(1001))
	svc := NewService(db)
	m1, err := svc.Remember(ctx, "u1", "我叫张三", "", "test")
	if err != nil || m1 == nil || m1.ID == 0 {
		t.Fatalf("remember: %v %+v", err, m1)
	}
	// 幂等：内容仅空白差异 -> 同一行，不新增。
	m2, err := svc.Remember(ctx, "u1", "  我叫张三  ", "标签", "test")
	if err != nil || m2 == nil || m2.ID != m1.ID {
		t.Fatalf("幂等去重失败: m1=%+v m2=%+v err=%v", m1, m2, err)
	}
	hit, err := svc.Recall(ctx, "u1", "我叫什么名字", 3)
	if err != nil || len(hit) == 0 || !strings.Contains(hit[0].Content, "张三") {
		t.Fatalf("recall 失败: %+v err=%v", hit, err)
	}
	// 无关问题不应召回。
	if r, _ := svc.Recall(ctx, "u1", "量子纠缠实验原理", 3); len(r) != 0 {
		t.Fatalf("无关查询不应命中: %+v", r)
	}
	// 他人记忆互不可见。
	if r, _ := svc.Recall(ctx, "u2", "我叫什么名字", 3); len(r) != 0 {
		t.Fatalf("跨用户不应命中: %+v", r)
	}
	rows, total, err := svc.List(ctx, "u1", "", 1, 10)
	if err != nil || total < 1 || len(rows) != 1 {
		t.Fatalf("list: total=%d rows=%d err=%v", total, len(rows), err)
	}
	if err := svc.Forget(ctx, []idgen.ID{m1.ID}); err != nil {
		t.Fatalf("forget: %v", err)
	}
	if r, _ := svc.Recall(ctx, "u1", "我叫什么名字", 3); len(r) != 0 {
		t.Fatalf("删除后不应再召回: %+v", r)
	}
}

// ---- 测试用 DSN/SQL 辅助（与 ragapi / ragengine 集成测试同口径：自建自删临时库）----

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
