package ragengine

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/go-sql-driver/mysql"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"

	"nextrag--git/pkg/idgen"
)

// TestNativeMySQL 在真实 MySQL 上跑通 native 引擎全链路（迁移 019 的 SQL + 引擎读写）。
// 默认跳过；设 NEXRAG_TEST_DSN 启用，例如：
//
//	$env:NEXRAG_TEST_DSN='root:root@tcp(127.0.0.1:3306)/'
//
// DSN 的库名部分会被忽略：测试自建并自删一个临时库 nexrag_it。
func TestNativeMySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("NEXRAG_TEST_DSN"))
	if dsn == "" {
		t.Skip("set NEXRAG_TEST_DSN to run the MySQL integration test")
	}
	if err := idgen.Init(1); err != nil {
		t.Fatalf("idgen: %v", err)
	}
	const scratch = "nexrag_it"

	// 1) 建临时库（去掉 DSN 里的库名，改连到 nexrag_it）。
	admin, err := sql.Open("mysql", stripDB(dsn))
	if err != nil {
		t.Fatalf("open admin: %v", err)
	}
	defer admin.Close()
	if _, err := admin.Exec("CREATE DATABASE IF NOT EXISTS `" + scratch + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci"); err != nil {
		t.Fatalf("create database (check NEXRAG_TEST_DSN credentials): %v", err)
	}
	defer func() { _, _ = admin.Exec("DROP DATABASE IF EXISTS `" + scratch + "`") }()

	// 2) 直接执行迁移 019，验证 SQL 本身可用。
	db, err := gorm.Open(gormmysql.New(gormmysql.Config{DSN: withDB(dsn, scratch)}), &gorm.Config{})
	if err != nil {
		t.Fatalf("gorm open: %v", err)
	}
	mig, err := os.ReadFile(filepath.Join("..", "..", "migrations", "business", "mysql", "019_ragengine_native.sql"))
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	for _, stmt := range splitSQL(string(mig)) {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("migration stmt failed: %v\nSQL: %s", err, stmt)
		}
	}

	// 3) 习题全链路。
	ctx := context.Background()
	eng := NewNative(Config{Kind: "native", DB: db})

	dsID, err := eng.UpsertDataset(ctx, Dataset{Name: "IT 手册", ChunkTokenNum: 50, Similarity: 0})
	if err != nil {
		t.Fatalf("UpsertDataset: %v", err)
	}
	if dsID == "" {
		t.Fatal("empty dataset id")
	}
	content := strings.Repeat("如何重置管理员密码：进入系统设置，点击「重置密码」，按提示输入新密码即可完成。", 40) +
		"\n" + strings.Repeat("本节介绍数据库备份与恢复流程，请先停止写入再执行备份。", 40)
	res, err := eng.Ingest(ctx, IngestRequest{DatasetID: dsID, DocID: "1001", Name: "手册", Filename: "a.txt", ContentType: "text/plain", Data: []byte(content)})
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if res.Status != StatusDone || res.EngineDocID == "" {
		t.Fatalf("Ingest result = %+v", res)
	}
	st, err := eng.IngestStatus(ctx, dsID, res.EngineDocID)
	if err != nil {
		t.Fatalf("IngestStatus: %v", err)
	}
	if st.Status != StatusDone || st.ChunkCount == 0 {
		t.Fatalf("IngestStatus = %+v", st)
	}

	chunks, err := eng.ListChunks(ctx, dsID, res.EngineDocID)
	if err != nil {
		t.Fatalf("ListChunks: %v", err)
	}
	if len(chunks) != st.ChunkCount || len(chunks) < 2 {
		t.Fatalf("chunks=%d, want %d and >=2", len(chunks), st.ChunkCount)
	}

	// 命中：问题只在文档前半段出现。
	hit, err := eng.Retrieve(ctx, RetrieveQuery{DatasetIDs: []string{dsID}, Question: "如何重置管理员密码", TopK: 5})
	if err != nil {
		t.Fatalf("Retrieve: %v", err)
	}
	if len(hit.Chunks) == 0 {
		t.Fatal("expected at least one hit")
	}
	if hit.Chunks[0].DocumentID != res.EngineDocID {
		t.Fatalf("hit doc = %s, want %s", hit.Chunks[0].DocumentID, res.EngineDocID)
	}

	// 阈值过滤：用「部分匹配」的问题（文档里没有该原句）——阈值 0.9 下应被过滤掉。
	loose, err := eng.Retrieve(ctx, RetrieveQuery{DatasetIDs: []string{dsID}, Question: "重置密码的步骤", TopK: 20})
	if err != nil {
		t.Fatalf("Retrieve loose: %v", err)
	}
	if len(loose.Chunks) == 0 {
		t.Fatal("partial-match query should still hit by coverage")
	}
	strict, err := eng.Retrieve(ctx, RetrieveQuery{DatasetIDs: []string{dsID}, Question: "重置密码的步骤", TopK: 20, Similarity: 0.9})
	if err != nil {
		t.Fatalf("Retrieve strict: %v", err)
	}
	if len(strict.Chunks) >= len(loose.Chunks) {
		t.Fatalf("strict=%d should be < loose=%d", len(strict.Chunks), len(loose.Chunks))
	}

	// AllowDocIDs 下推：允许不存在的文档 -> 空结果。
	none, err := eng.Retrieve(ctx, RetrieveQuery{DatasetIDs: []string{dsID}, Question: "如何重置管理员密码", TopK: 5, AllowDocIDs: []string{"999999"}})
	if err != nil {
		t.Fatalf("Retrieve allow: %v", err)
	}
	if len(none.Chunks) != 0 {
		t.Fatalf("allow mismatch -> %d chunks", len(none.Chunks))
	}

	// 编辑分块内容后应能被新问题命中。
	target := chunks[0]
	if err := eng.UpdateChunk(ctx, dsID, res.EngineDocID, target.ID, "独特的检索哨兵词：星舰引擎冷却液规格说明。"); err != nil {
		t.Fatalf("UpdateChunk: %v", err)
	}
	sentinel, err := eng.Retrieve(ctx, RetrieveQuery{DatasetIDs: []string{dsID}, Question: "星舰引擎冷却液规格", TopK: 5})
	if err != nil {
		t.Fatalf("Retrieve sentinel: %v", err)
	}
	if len(sentinel.Chunks) == 0 || sentinel.Chunks[0].ID != target.ID {
		t.Fatalf("sentinel top = %+v", sentinel.Chunks)
	}

	// 停用该分块后不应再被命中。
	if err := eng.SetChunkEnabled(ctx, dsID, res.EngineDocID, target.ID, false); err != nil {
		t.Fatalf("SetChunkEnabled: %v", err)
	}
	after, err := eng.Retrieve(ctx, RetrieveQuery{DatasetIDs: []string{dsID}, Question: "星舰引擎冷却液规格", TopK: 5})
	if err != nil {
		t.Fatalf("Retrieve after disable: %v", err)
	}
	if len(after.Chunks) != 0 {
		t.Fatalf("disabled chunk still hit: %+v", after.Chunks)
	}
	if err := eng.SetChunkEnabled(ctx, dsID, res.EngineDocID, target.ID, true); err != nil {
		t.Fatalf("re-enable: %v", err)
	}

	// 删除文档 -> 分块清空；删除 dataset -> 全清。
	if err := eng.DeleteDocument(ctx, dsID, res.EngineDocID); err != nil {
		t.Fatalf("DeleteDocument: %v", err)
	}
	if _, err := eng.IngestStatus(ctx, dsID, res.EngineDocID); err == nil {
		t.Fatal("IngestStatus should fail after DeleteDocument")
	}
	if err := eng.DeleteDataset(ctx, dsID); err != nil {
		t.Fatalf("DeleteDataset: %v", err)
	}
	var cnt int64
	if err := db.Table("biz_rag_engine_dataset").Where("id = ?", dsID).Count(&cnt).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if cnt != 0 {
		t.Fatalf("dataset not deleted: %d", cnt)
	}
}

// stripDB 把 DSN 的库名部分置空（保留 root:pass@tcp(host:port)/ 前缀）。
func stripDB(dsn string) string {
	s := strings.TrimRight(dsn, "/")
	if i := strings.LastIndex(s, "/"); i >= 0 {
		if j := strings.Index(s, ")//"); j >= 0 { // 形如 ...)/dbname
			return s[:j+2] + "/"
		}
		return s[:i+1]
	}
	return s + "/"
}

// withDB 给 DSN 换上指定库名。
func withDB(dsn, name string) string {
	return strings.TrimRight(stripDB(dsn), "/") + "/" + name + "?charset=utf8mb4&parseTime=true&loc=UTC"

}

// splitSQL 按分号切 SQL 并去掉 -- 注释行与空语句。
func splitSQL(sqlText string) []string {
	var out []string
	for _, raw := range strings.Split(sqlText, ";") {
		var lines []string
		for _, ln := range strings.Split(raw, "\n") {
			if strings.HasPrefix(strings.TrimSpace(ln), "--") {
				continue
			}
			lines = append(lines, ln)
		}
		if s := strings.TrimSpace(strings.Join(lines, "\n")); s != "" {
			out = append(out, s)
		}
	}
	return out
}
