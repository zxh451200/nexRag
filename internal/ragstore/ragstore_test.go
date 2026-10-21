package ragstore

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestS3RoundTripAndSigning 用 httptest 假 S3 验证 Put/Get/Stat/Delete 往返与 SigV4 请求头。
func TestS3RoundTripAndSigning(t *testing.T) {
	const bucket = "bucket"
	var mu sync.Mutex
	objects := map[string][]byte{}
	type rec struct {
		method, path, auth, contentSHA string
		body                           []byte
	}
	var puts []rec

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		key := strings.TrimPrefix(r.URL.Path, "/"+bucket+"/")
		switch r.Method {
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			objects[key] = b
			puts = append(puts, rec{method: r.Method, path: r.URL.Path,
				auth: r.Header.Get("Authorization"), contentSHA: r.Header.Get("x-amz-content-sha256"), body: b})
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case http.MethodHead:
			mu.Lock()
			b, ok := objects[key]
			mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(b)))
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			mu.Lock()
			b, ok := objects[key]
			mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(b)
		case http.MethodDelete:
			mu.Lock()
			delete(objects, key)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	st, err := New(Config{Kind: "s3", Endpoint: srv.URL, Region: "us-east-1", Bucket: bucket,
		AccessKey: "AKIDEXAMPLE", SecretKey: "secret", AllowPrivate: true})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	data := []byte("hello-object-store")

	if err := st.Put(ctx, "ragdoc/123/v1.bin", data); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, err := st.Get(ctx, "ragdoc/123/v1.bin")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !bytes.Equal(got, data) {
		t.Fatalf("Get = %q, want %q", got, data)
	}
	n, err := st.Stat(ctx, "ragdoc/123/v1.bin")
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if n != int64(len(data)) {
		t.Fatalf("Stat = %d, want %d", n, len(data))
	}
	if err := st.Delete(ctx, "ragdoc/123/v1.bin"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := st.Stat(ctx, "ragdoc/123/v1.bin"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Stat after Delete = %v, want ErrNotFound", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(puts) != 1 {
		t.Fatalf("PUT 次数 = %d, want 1", len(puts))
	}
	p := puts[0]
	if p.path != "/bucket/ragdoc/123/v1.bin" {
		t.Errorf("URL 应是 path-style = %q", p.path)
	}
	if !strings.HasPrefix(p.auth, "AWS4-HMAC-SHA256 Credential=") {
		t.Errorf("Authorization 前缀错误 = %q", p.auth)
	}
	if !strings.Contains(p.auth, "AKIDEXAMPLE/") || !strings.Contains(p.auth, "/s3/aws4_request") {
		t.Errorf("Credential scope 错误 = %q", p.auth)
	}
	if want := hexSHA256(data); p.contentSHA != want {
		t.Errorf("x-amz-content-sha256 = %q, want %q", p.contentSHA, want)
	}
}

// TestS3PresignGetStable 验证预签名 URL 含签名/有效期，且同一 key + 固定时钟可复现。
func TestS3PresignGetStable(t *testing.T) {
	st, err := New(Config{Kind: "s3", Endpoint: "https://203.0.113.10", Region: "us-east-1",
		Bucket: "bucket", AccessKey: "AKIDEXAMPLE", SecretKey: "secret", AllowPrivate: true})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ss, ok := st.(*s3Store)
	if !ok {
		t.Fatalf("store 类型 = %T", st)
	}
	ss.now = func() time.Time { return time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC) }

	u1, err := ss.PresignGet(context.Background(), "ragdoc/9/v1.bin", time.Hour)
	if err != nil {
		t.Fatalf("PresignGet: %v", err)
	}
	u2, err := ss.PresignGet(context.Background(), "ragdoc/9/v1.bin", time.Hour)
	if err != nil {
		t.Fatalf("PresignGet: %v", err)
	}
	if u1 != u2 {
		t.Fatalf("同一 key+固定时钟签名应可复现:\n%s\n%s", u1, u2)
	}
	for _, want := range []string{"X-Amz-Algorithm=AWS4-HMAC-SHA256", "X-Amz-Signature=", "X-Amz-Expires=3600", "X-Amz-SignedHeaders=host", "X-Amz-Credential=AKIDEXAMPLE"} {
		if !strings.Contains(u1, want) {
			t.Errorf("预签名 URL 缺少 %q: %s", want, u1)
		}
	}
	if !strings.HasPrefix(u1, "https://203.0.113.10/bucket/ragdoc/9/v1.bin?") {
		t.Errorf("预签名 URL 应为 path-style: %s", u1)
	}
}

// TestLocalStoreRoundTrip 本地实现：往返 + 原子覆盖 + 拒绝非法 key。
func TestLocalStoreRoundTrip(t *testing.T) {
	st, err := New(Config{Kind: "local", LocalDir: t.TempDir()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()

	if err := st.Put(ctx, "a/b.bin", []byte("xyz")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if err := st.Put(ctx, "a/b.bin", []byte("xyz-2")); err != nil {
		t.Fatalf("Put 覆盖: %v", err)
	}
	got, err := st.Get(ctx, "a/b.bin")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if string(got) != "xyz-2" {
		t.Fatalf("Get = %q, want xyz-2", got)
	}
	if n, err := st.Stat(ctx, "a/b.bin"); err != nil || n != 5 {
		t.Fatalf("Stat = %d, %v", n, err)
	}
	if err := st.Delete(ctx, "a/b.bin"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := st.Get(ctx, "a/b.bin"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after Delete = %v", err)
	}
	if u, err := st.PresignGet(ctx, "a/b.bin", time.Hour); err != nil || u != "" {
		t.Fatalf("本地 PresignGet = %q, %v (want \"\", nil)", u, err)
	}

	for _, bad := range []string{"../escape", "/abs/path", "a/../../b", "C:/x", "", "   "} {
		if err := st.Put(ctx, bad, []byte("x")); err == nil {
			t.Errorf("Put(%q) 应被拒绝", bad)
		}
		if _, err := st.Get(ctx, bad); err == nil {
			t.Errorf("Get(%q) 应被拒绝", bad)
		}
	}
}

// TestFromEnv 验证各环境变量解析与默认值。
func TestFromEnv(t *testing.T) {
	t.Setenv("NEXRAG_OBJSTORE_KIND", "s3")
	t.Setenv("NEXRAG_OBJSTORE_ENDPOINT", "https://s3.example.com")
	t.Setenv("NEXRAG_OBJSTORE_REGION", "cn-north-1")
	t.Setenv("NEXRAG_OBJSTORE_BUCKET", "nexrag")
	t.Setenv("NEXRAG_OBJSTORE_ACCESS_KEY", "AK")
	t.Setenv("NEXRAG_OBJSTORE_SECRET_KEY", "SK")
	t.Setenv("NEXRAG_OBJSTORE_SESSION_TOKEN", "TOK")
	t.Setenv("NEXRAG_OBJSTORE_PREFIX", "tenant-1/")
	t.Setenv("NEXRAG_OBJSTORE_LOCAL_DIR", "D:/tmp/objects")
	t.Setenv("NEXRAG_OBJSTORE_ALLOW_PRIVATE", "true")

	c := FromEnv()
	if c.Kind != "s3" || c.Endpoint != "https://s3.example.com" || c.Region != "cn-north-1" ||
		c.Bucket != "nexrag" || c.AccessKey != "AK" || c.SecretKey != "SK" || c.SessionToken != "TOK" ||
		c.Prefix != "tenant-1/" || c.LocalDir != "D:/tmp/objects" || !c.AllowPrivate {
		t.Fatalf("FromEnv 解析错误: %+v", c)
	}

	t.Run("默认值", func(t *testing.T) {
		keys := []string{"NEXRAG_OBJSTORE_KIND", "NEXRAG_OBJSTORE_LOCAL_DIR", "NEXRAG_OBJSTORE_ALLOW_PRIVATE"}
		old := map[string]*string{}
		for _, k := range keys {
			if v, ok := os.LookupEnv(k); ok {
				v := v
				old[k] = &v
			} else {
				old[k] = nil
			}
			_ = os.Unsetenv(k)
		}
		t.Cleanup(func() {
			for k, v := range old {
				if v == nil {
					_ = os.Unsetenv(k)
				} else {
					_ = os.Setenv(k, *v)
				}
			}
		})
		d := FromEnv()
		if d.Kind != "off" {
			t.Errorf("默认 Kind = %q, want off", d.Kind)
		}
		if d.LocalDir != "data/objects" {
			t.Errorf("默认 LocalDir = %q, want data/objects", d.LocalDir)
		}
		if d.AllowPrivate {
			t.Errorf("默认 AllowPrivate 应为 false")
		}
	})
}

// TestNewSSRFGuard 默认拦截私网 / 回环 / 链路本地 endpoint；AllowPrivate=true 放行。
func TestNewSSRFGuard(t *testing.T) {
	base := Config{Kind: "s3", Bucket: "b", AccessKey: "a", SecretKey: "s"}

	blocked := base
	blocked.Endpoint = "http://169.254.169.254/"
	if _, err := New(blocked); err == nil {
		t.Fatal("169.254.169.254 默认应被拒绝")
	}

	allowed := blocked
	allowed.AllowPrivate = true
	st, err := New(allowed)
	if err != nil {
		t.Fatalf("AllowPrivate=true 应放行: %v", err)
	}
	if st == nil {
		t.Fatal("store 不应为 nil")
	}

	for _, ep := range []string{"http://127.0.0.1:9000", "http://10.0.0.5", "http://172.16.3.4", "http://192.168.1.10", "https://[::1]:9000"} {
		cfg := base
		cfg.Endpoint = ep
		if _, err := New(cfg); err == nil {
			t.Errorf("%s 默认应被拒绝", ep)
		}
	}

	// 非法 scheme 也应拒绝。
	if _, err := New(Config{Kind: "s3", Endpoint: "ftp://s3.example.com", Bucket: "b", AccessKey: "a", SecretKey: "s"}); err == nil {
		t.Error("非 http/https endpoint 应被拒绝")
	}
}

// TestNewOff 未启用时 New 返回 (nil, nil)。
func TestNewOff(t *testing.T) {
	for _, kind := range []string{"", "off", "OFF"} {
		st, err := New(Config{Kind: kind})
		if err != nil || st != nil {
			t.Fatalf("New(kind=%q) = %v, %v; want nil, nil", kind, st, err)
		}
	}
	if _, err := New(Config{Kind: "weird"}); err == nil {
		t.Error("未知 kind 应报错")
	}
}
