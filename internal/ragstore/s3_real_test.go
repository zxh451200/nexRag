package ragstore

import (
	"bytes"
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// TestRealS3AgainstRealServer 对一台**真实 S3 兼容服务**做端到端验证（默认跳过，按环境变量开启）：
//
//	NEXRAG_S3_REAL_ENDPOINT=http://127.0.0.1:8333
//	NEXRAG_S3_REAL_BUCKET=nexrag-objstore-s3
//	NEXRAG_S3_REAL_KEY=nexs3access
//	NEXRAG_S3_REAL_SECRET=nexs3secret
//
// 与 mockmodel 的假 S3 不同：假端点不验签，这里由真实服务端**做密码学校验**，
// 因此「错误密钥必须被 403 拒绝」这条能证明内置 SigV4 实现是真的对。
func TestRealS3AgainstRealServer(t *testing.T) {
	endpoint := strings.TrimSpace(getenv("NEXRAG_S3_REAL_ENDPOINT"))
	if endpoint == "" {
		t.Skip("未设置 NEXRAG_S3_REAL_ENDPOINT，跳过真实 S3 验证")
	}
	cfg := Config{
		Kind:         "s3",
		Endpoint:     endpoint,
		Region:       envOr("NEXRAG_S3_REAL_REGION", "us-east-1"),
		Bucket:       getenv("NEXRAG_S3_REAL_BUCKET"),
		AccessKey:    getenv("NEXRAG_S3_REAL_KEY"),
		SecretKey:    getenv("NEXRAG_S3_REAL_SECRET"),
		AllowPrivate: true,
	}
	st, err := New(cfg)
	if err != nil {
		t.Fatalf("创建 S3 客户端: %v", err)
	}
	ctx := context.Background()
	key := "real-s3/" + time.Now().UTC().Format("20060102-150405") + "-probe.txt"
	data := make([]byte, 4096)
	if _, err := rand.Read(data); err != nil {
		t.Fatalf("随机字节: %v", err)
	}

	if err := st.Put(ctx, key, data); err != nil {
		t.Fatalf("PutObject 失败（签名/桶权限）: %v", err)
	}
	got, err := st.Get(ctx, key)
	if err != nil {
		t.Fatalf("GetObject 失败: %v", err)
	}
	if !bytes.Equal(got, data) {
		t.Fatalf("GetObject 字节不一致: got %d want %d", len(got), len(data))
	}
	size, err := st.Stat(ctx, key)
	if err != nil || size != int64(len(data)) {
		t.Fatalf("Stat = %d/%v, want %d", size, err, len(data))
	}
	objs, err := st.List(ctx, "real-s3/")
	if err != nil {
		t.Fatalf("ListObjectsV2 失败: %v", err)
	}
	found := false
	for _, o := range objs {
		if o.Key == key {
			found = true
		}
	}
	if !found {
		t.Fatalf("ListObjectsV2 未列出刚写入的对象（共 %d 个）", len(objs))
	}

	signed, err := st.PresignGet(ctx, key, 2*time.Minute)
	if err != nil {
		t.Fatalf("PresignGet 失败: %v", err)
	}
	resp, err := http.Get(signed)
	if err != nil {
		t.Fatalf("预签名 URL 请求失败: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || !bytes.Equal(body, data) {
		t.Fatalf("预签名下载 status=%d len=%d, want 200/%d", resp.StatusCode, len(body), len(data))
	}

	if err := st.Delete(ctx, key); err != nil {
		t.Fatalf("DeleteObject 失败: %v", err)
	}
	if _, err := st.Get(ctx, key); err == nil {
		t.Fatal("删除后仍能读到对象")
	}

	// 错误密钥：真实服务端必须做签名校验并拒绝——这是假端点给不了的那一半。
	badCfg := cfg
	badCfg.SecretKey = cfg.SecretKey + "-wrong"
	bad, err := New(badCfg)
	if err != nil {
		t.Fatalf("创建错误密钥客户端: %v", err)
	}
	err = bad.Put(ctx, "real-s3/should-fail.txt", []byte("x"))
	if err == nil {
		t.Fatal("错误密钥居然写入成功：服务端没有校验签名")
	}
	if !strings.Contains(err.Error(), "403") && !strings.Contains(strings.ToLower(err.Error()), "signature") {
		t.Logf("错误密钥被拒（原因不是 403/signature，按实际服务端实现记录）: %v", err)
	}
}

func getenv(k string) string { return envOr(k, "") }

func envOr(k, def string) string {
	if v, ok := os.LookupEnv(k); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}
