package ragops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"

	"nextrag--git/core/cache"
	"nextrag--git/core/config"
	"nextrag--git/core/response"
	"nextrag--git/core/tenant"
	"nextrag--git/internal/ragcrypto"
)

func newMaintSvc(t *testing.T) (*Service, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(gormmysql.New(gormmysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
		&gorm.Config{DisableAutomaticPing: true, SkipDefaultTransaction: true})
	if err != nil {
		t.Fatal(err)
	}
	return NewService(db), mock
}

func statusOf(t *testing.T, err error) int {
	t.Helper()
	var re *response.Error
	if !errors.As(err, &re) {
		t.Fatalf("want *response.Error, got %v", err)
	}
	return re.Status
}

func ctxT1() context.Context { return tenant.With(context.Background(), 1) }

// TestClearCacheUnknownScope 未知 scope -> 400（不查库）。
func TestClearCacheUnknownScope(t *testing.T) {
	svc, _ := newMaintSvc(t)
	_, err := svc.ClearCache(ctxT1(), "bogus")
	if got := statusOf(t, err); got != 400 {
		t.Fatalf("status = %d, want 400", got)
	}
}

// TestClearCacheAllNilCache scope=all 且缓存未注入：枚举渠道 / 文档后返回 cleared=0。
func TestClearCacheAllNilCache(t *testing.T) {
	svc, mock := newMaintSvc(t)
	mock.ExpectQuery("SELECT id, provider FROM biz_rag_channel").
		WillReturnRows(sqlmock.NewRows([]string{"id", "provider"}).AddRow(int64(7), "wecom"))
	mock.ExpectQuery("SELECT id FROM biz_rag_document").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(9)))
	res, err := svc.ClearCache(ctxT1(), "all")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if res.Cleared != 0 {
		t.Fatalf("cleared = %d, want 0 (cache nil)", res.Cleared)
	}
	// wecom 渠道 1 个 token 键 + 文档 1 个 attempt/alerted 共 2 键。
	if len(res.Keys) != 3 {
		t.Fatalf("keys = %v, want 3", res.Keys)
	}
}

// TestReindexKBNotFound 未知 KB -> 404。
func TestReindexKBNotFound(t *testing.T) {
	svc, mock := newMaintSvc(t)
	mock.ExpectQuery("SELECT id FROM biz_rag_kb WHERE id").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	_, err := svc.Reindex(ctxT1(), ReindexForm{KBID: "1"})
	if got := statusOf(t, err); got != 404 {
		t.Fatalf("status = %d, want 404", got)
	}
}

// TestReindexOverLimit 文档数超过限量 -> 400。
func TestReindexOverLimit(t *testing.T) {
	svc, mock := newMaintSvc(t)
	mock.ExpectQuery("SELECT id FROM biz_rag_kb WHERE id").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(1)))
	rows := sqlmock.NewRows([]string{"id", "kb_id", "tenant_id"})
	for i := 0; i < maintenanceReindexMaxDocs+1; i++ {
		rows.AddRow(int64(i+1), int64(1), int64(1))
	}
	mock.ExpectQuery("FROM biz_rag_document WHERE tenant_id").
		WillReturnRows(rows)
	_, err := svc.Reindex(ctxT1(), ReindexForm{KBID: "1"})
	if got := statusOf(t, err); got != 400 {
		t.Fatalf("status = %d, want 400", got)
	}
}

// TestReindexEmptyKB 空 KB -> 200 且 total=0。
func TestReindexEmptyKB(t *testing.T) {
	svc, mock := newMaintSvc(t)
	mock.ExpectQuery("SELECT id FROM biz_rag_kb WHERE id").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(1)))
	mock.ExpectQuery("FROM biz_rag_document WHERE tenant_id").
		WillReturnRows(sqlmock.NewRows([]string{"id", "kb_id"}))
	res, err := svc.Reindex(ctxT1(), ReindexForm{KBID: "1"})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if res.Total != 0 || res.OK != 0 || res.Failed != 0 {
		t.Fatalf("empty KB = %+v, want all zero", res)
	}
}

// TestReindexInvalidKBID 非十进制 kbId -> 400。
func TestReindexInvalidKBID(t *testing.T) {
	svc, _ := newMaintSvc(t)
	_, err := svc.Reindex(ctxT1(), ReindexForm{KBID: "abc"})
	if got := statusOf(t, err); got != 400 {
		t.Fatalf("status = %d, want 400", got)
	}
}

// writeBackupFile 在指定目录写一份最小备份，返回文件名。
func writeBackupFile(t *testing.T, dir, name, payload string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(payload), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestRestoreDryRunDefault dryRun 缺省为 true，返回每表行数。
func TestRestoreDryRunDefault(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NEXRAG_OBJSTORE_KIND", "off")
	t.Setenv("NEXRAG_BACKUP_DIR", dir)
	name := "20260101000000.json"
	writeBackupFile(t, dir, name, `{"version":1,"createdAt":"2026-01-01T00:00:00Z","tenantId":"1","tables":{"biz_rag_kb":[{"id":1}]}}`)
	svc, mock := newMaintSvc(t)
	mock.ExpectQuery("FROM information_schema.tables").
		WillReturnRows(sqlmock.NewRows([]string{"c"}).AddRow(int64(1)))
	res, err := svc.Restore(ctxT1(), RestoreForm{Key: name})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !res.DryRun {
		t.Fatalf("dryRun 缺省应为 true")
	}
	if res.Tables["biz_rag_kb"] != 1 {
		t.Fatalf("tables[biz_rag_kb] = %d, want 1", res.Tables["biz_rag_kb"])
	}
}

// TestRestoreUnknownAndMissingTable 备份里的非候选表 -> unknownTables；库里不存在 -> missingTables。
func TestRestoreUnknownAndMissingTable(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NEXRAG_OBJSTORE_KIND", "off")
	t.Setenv("NEXRAG_BACKUP_DIR", dir)
	name := "20260101000001.json"
	writeBackupFile(t, dir, name, `{"version":1,"createdAt":"2026-01-01T00:00:00Z","tenantId":"1","tables":{"biz_rag_kb":[{"id":1}],"weird_table":[{"id":1}]}}`)
	svc, mock := newMaintSvc(t)
	// sortedTableKeys 先 biz_rag_kb（候选，表存在），后 weird_table（非候选 -> unknown，不查表存在性）。
	mock.ExpectQuery("FROM information_schema.tables").
		WillReturnRows(sqlmock.NewRows([]string{"c"}).AddRow(int64(1)))
	res, err := svc.Restore(ctxT1(), RestoreForm{Key: name})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(res.UnknownTables) != 1 || res.UnknownTables[0] != "weird_table" {
		t.Fatalf("unknownTables = %v, want [weird_table]", res.UnknownTables)
	}
}

// TestRestoreDryRunFalseNeedsConfirm dryRun=false 但缺 confirm -> 400。
func TestRestoreDryRunFalseNeedsConfirm(t *testing.T) {
	svc, _ := newMaintSvc(t)
	f := false
	_, err := svc.Restore(ctxT1(), RestoreForm{Key: "20260101000000.json", DryRun: &f})
	if got := statusOf(t, err); got != 400 {
		t.Fatalf("status = %d, want 400", got)
	}
}

// TestRestoreInvalidKey 非法 key -> 400。
func TestRestoreInvalidKey(t *testing.T) {
	svc, _ := newMaintSvc(t)
	for _, k := range []string{"", "../evil.json", "/abs/x.json", "a/../b.json"} {
		_, err := svc.Restore(ctxT1(), RestoreForm{Key: k})
		if got := statusOf(t, err); got != 400 {
			t.Fatalf("key %q: status = %d, want 400", k, got)
		}
	}
}

// TestRestoreNotFound key 合法但文件不存在 -> 404。
func TestRestoreNotFound(t *testing.T) {
	t.Setenv("NEXRAG_OBJSTORE_KIND", "off")
	t.Setenv("NEXRAG_BACKUP_DIR", t.TempDir())
	svc, _ := newMaintSvc(t)
	_, err := svc.Restore(ctxT1(), RestoreForm{Key: "20990101000000.json"})
	if got := statusOf(t, err); got != 404 {
		t.Fatalf("status = %d, want 404", got)
	}
}

// TestTenantTablesFilter 单次 information_schema 查询后，候选表按 tenant_id 存在性分流。
func TestTenantTablesFilter(t *testing.T) {
	svc, mock := newMaintSvc(t)
	mock.ExpectQuery("FROM information_schema.columns").
		WillReturnRows(sqlmock.NewRows([]string{"table_name"}).
			AddRow("biz_rag_kb").AddRow("biz_rag_document"))
	inc, skip, err := svc.tenantTables(ctxT1())
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(inc) != 2 {
		t.Fatalf("included = %v, want 2", inc)
	}
	incSet := map[string]bool{}
	for _, t := range inc {
		incSet[t] = true
	}
	if !incSet["biz_rag_kb"] || !incSet["biz_rag_document"] {
		t.Fatalf("included = %v, want kb+document", inc)
	}
	skipSet := map[string]bool{}
	for _, t := range skip {
		skipSet[t] = true
	}
	if !skipSet["biz_rag_engine_document"] {
		t.Fatalf("skipped 应含 biz_rag_engine_document, got %v", skip)
	}
	if len(inc)+len(skip) != len(backupCandidateTables) {
		t.Fatalf("included+skipped = %d, want %d", len(inc)+len(skip), len(backupCandidateTables))
	}
}

// TestValidBackupKey 覆盖合法 / 非法 key。
func TestValidBackupKey(t *testing.T) {
	cases := map[string]bool{
		"20260101000000.json":                        true,
		"maintenance/backup/20260101000000.json":     true,
		"":                                           false,
		"../x.json":                                  false,
		"maintenance/backup/../x.json":               false,
		"maintenance/backup/a/b.json":                false,
		"maintenance/backup/x.txt":                   false,
		"20260101000000.json.enc":                    true,
		"maintenance/backup/20260101000000.json.enc": true,
		"maintenance/backup/a.json.enc.bak":          false,
		"/abs.json":                                  false,
		"sub/x.json":                                 false,
		"maintenance\\backup\\x.json":                false,
	}
	for k, want := range cases {
		if got := validBackupKey(k); got != want {
			t.Fatalf("validBackupKey(%q) = %v, want %v", k, got, want)
		}
	}
}

// wrappedCache 模拟 core/metrics.meteredCache：内嵌一层 cache.Cache，用于验证 cacheKind 解包。
type wrappedCache struct{ cache.Cache }

// TestCacheKind 缓存驱动推断：nil -> unknown；memory -> mem；内嵌包装 -> 解包后 mem。
func TestCacheKind(t *testing.T) {
	if got := cacheKind(nil); got != "unknown" {
		t.Fatalf("cacheKind(nil) = %q, want unknown", got)
	}
	mem, err := cache.New(config.Cache{Driver: "memory"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = mem.Close() }()
	if got := cacheKind(mem); got != "mem" {
		t.Fatalf("cacheKind(memory) = %q, want mem", got)
	}
	if got := cacheKind(wrappedCache{mem}); got != "mem" {
		t.Fatalf("cacheKind(wrapped memory) = %q, want mem", got)
	}
}

// TestBackupEncryptEnabled 环境变量真值判定。
func TestBackupEncryptEnabled(t *testing.T) {
	for _, v := range []string{"1", "true", "TRUE", "yes", "on"} {
		t.Setenv(envBackupEncrypt, v)
		if !backupEncryptEnabled() {
			t.Fatalf("%q 应视为启用", v)
		}
	}
	for _, v := range []string{"", "0", "false", "no", "off"} {
		t.Setenv(envBackupEncrypt, v)
		if backupEncryptEnabled() {
			t.Fatalf("%q 不应视为启用", v)
		}
	}
}

// TestDecodeBackupPayload 明文 JSON 直通；加密载荷（sm4:v1:）解密后解析；垃圾 / 被篡改载荷报错。
func TestDecodeBackupPayload(t *testing.T) {
	plain := []byte(`{"version":1,"tables":{}}`)
	got, err := decodeBackupPayload(plain)
	if err != nil || string(got) != string(plain) {
		t.Fatalf("明文直通失败: %q %v", got, err)
	}
	if _, err := decodeBackupPayload([]byte("not-json-not-cipher")); err == nil {
		t.Fatal("垃圾载荷必须报错")
	}

	t.Setenv(ragcrypto.EnvCipher, "sm4")
	t.Setenv(ragcrypto.EnvKey, "hex:"+strings.Repeat("7a", 32))
	ragcrypto.ResetKeyCache()
	defer ragcrypto.ResetKeyCache()
	enc, err := ragcrypto.Encrypt(string(plain))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, ragcrypto.CipherPrefix) {
		t.Fatalf("期望 sm4 前缀，得到 %q", enc)
	}
	got, err = decodeBackupPayload([]byte(enc))
	if err != nil || string(got) != string(plain) {
		t.Fatalf("加密载荷解密失败: %q %v", got, err)
	}
	tampered := []byte(enc)
	mid := len(tampered) / 2
	if tampered[mid] == 'A' {
		tampered[mid] = 'B'
	} else {
		tampered[mid] = 'A'
	}
	if _, err := decodeBackupPayload(tampered); err == nil {
		t.Fatal("被篡改的加密载荷必须解密失败")
	}
}

// TestListLocalBackupsIncludesEncrypted 本地列举同时识别 .json 与 .json.enc，忽略其它扩展名。
func TestListLocalBackupsIncludesEncrypted(t *testing.T) {
	dir := t.TempDir()
	writeBackupFile(t, dir, "a.json", `{}`)
	writeBackupFile(t, dir, "b.json.enc", "cipher")
	writeBackupFile(t, dir, "c.txt", "x")
	items, err := listLocalBackups(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, it := range items {
		names[it.Name] = true
	}
	if !names["a.json"] || !names["b.json.enc"] || names["c.txt"] {
		t.Fatalf("列举结果异常: %v", names)
	}
}
