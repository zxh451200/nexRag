package ragstore

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestLocalStoreList(t *testing.T) {
	st, err := New(Config{Kind: "local", LocalDir: t.TempDir()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	for _, k := range []string{"maintenance/backup/b.json", "maintenance/backup/a.json", "other/x.bin"} {
		if err := st.Put(ctx, k, []byte("1234")); err != nil {
			t.Fatalf("Put(%s): %v", k, err)
		}
	}
	objs, err := st.List(ctx, "maintenance/backup/")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(objs) != 2 || objs[0].Key != "maintenance/backup/a.json" || objs[1].Key != "maintenance/backup/b.json" {
		t.Fatalf("List 结果 = %+v", objs)
	}
	if objs[0].Size != 4 || objs[0].ModifiedAt.IsZero() {
		t.Fatalf("对象元数据不完整: %+v", objs[0])
	}
	empty, err := st.List(ctx, "no-such-prefix/")
	if err != nil || len(empty) != 0 {
		t.Fatalf("空前缀 List = %+v, %v", empty, err)
	}
}

// TestS3ListObjectsV2 验证：翻页、prefix、响应解析，以及「独立重算 SigV4 签名」通过密码学校验
// （不再只检查 Authorization 头存在）。
func TestS3ListObjectsV2(t *testing.T) {
	fixed := time.Date(2026, 10, 24, 9, 0, 0, 0, time.UTC)
	const ak, sk = "AKIDEXAMPLE", "secret-example"
	var pages int
	var sigChecks []bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bucket" {
			t.Errorf("path = %q, want /bucket", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("list-type") != "2" || q.Get("prefix") != "maintenance/backup/" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		sigChecks = append(sigChecks, verifySigV4(r, ak, sk))
		pages++
		if pages == 1 {
			if q.Get("continuation-token") != "" {
				t.Errorf("第一页不应带 continuation-token")
			}
			fmt.Fprint(w, `<ListBucketResult><Contents><Key>maintenance/backup/a.json</Key><Size>10</Size><LastModified>2026-10-24T09:00:00.000Z</LastModified></Contents><IsTruncated>true</IsTruncated><NextContinuationToken>tok2</NextContinuationToken></ListBucketResult>`)
			return
		}
		if q.Get("continuation-token") != "tok2" {
			t.Errorf("第二页 continuation-token = %q", q.Get("continuation-token"))
		}
		fmt.Fprint(w, `<ListBucketResult><Contents><Key>maintenance/backup/b.json</Key><Size>20</Size><LastModified>2026-10-24T09:05:00Z</LastModified></Contents><IsTruncated>false</IsTruncated></ListBucketResult>`)
	}))
	defer srv.Close()

	st, err := New(Config{Kind: "s3", Endpoint: srv.URL, Region: "us-east-1", Bucket: "bucket",
		AccessKey: ak, SecretKey: sk, AllowPrivate: true})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ss := st.(*s3Store)
	ss.now = func() time.Time { return fixed }

	objs, err := ss.List(context.Background(), "maintenance/backup/")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if pages != 2 {
		t.Fatalf("pages = %d, want 2", pages)
	}
	if len(objs) != 2 || objs[0].Key != "maintenance/backup/a.json" || objs[1].Key != "maintenance/backup/b.json" {
		t.Fatalf("List = %+v", objs)
	}
	if objs[0].Size != 10 || objs[1].Size != 20 {
		t.Fatalf("Size = %d/%d", objs[0].Size, objs[1].Size)
	}
	if !objs[0].ModifiedAt.Equal(fixed) || !objs[1].ModifiedAt.Equal(fixed.Add(5*time.Minute)) {
		t.Fatalf("ModifiedAt = %v / %v", objs[0].ModifiedAt, objs[1].ModifiedAt)
	}
	for i, ok := range sigChecks {
		if !ok {
			t.Fatalf("第 %d 页 SigV4 签名校验失败", i+1)
		}
	}
}

func TestS3ListHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "AccessDenied", http.StatusForbidden)
	}))
	defer srv.Close()
	st, err := New(Config{Kind: "s3", Endpoint: srv.URL, Bucket: "bucket", AccessKey: "a", SecretKey: "b", AllowPrivate: true})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := st.List(context.Background(), "x/"); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("403 应为错误, got %v", err)
	}
}

// verifySigV4 独立重算 SigV4（不调用包内的 sign），用于密码学验证。
func verifySigV4(r *http.Request, accessKey, secret string) bool {
	auth := r.Header.Get("Authorization")
	parts := strings.SplitN(auth, " ", 2)
	if len(parts) != 2 || parts[0] != "AWS4-HMAC-SHA256" {
		return false
	}
	f := map[string]string{}
	for _, kv := range strings.Split(parts[1], ",") {
		kv = strings.TrimSpace(kv)
		if i := strings.Index(kv, "="); i > 0 {
			f[kv[:i]] = kv[i+1:]
		}
	}
	scope := strings.TrimPrefix(f["Credential"], accessKey+"/")
	if scope == "" || !strings.HasPrefix(scope, dateStampOf(r)) {
		return false
	}
	signed := f["SignedHeaders"]
	payload := r.Header.Get("x-amz-content-sha256")
	canon := strings.Join([]string{
		r.Method,
		awsEncode(r.URL.Path, false),
		canonicalQuery(r.URL),
		"host:" + r.Host + "\n" +
			"x-amz-content-sha256:" + payload + "\n" +
			"x-amz-date:" + r.Header.Get("x-amz-date") + "\n",
		signed,
		payload,
	}, "\n")
	sum := sha256.Sum256([]byte(canon))
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		r.Header.Get("x-amz-date"),
		scope,
		hex.EncodeToString(sum[:]),
	}, "\n")
	k := hmacSHA256Test([]byte("AWS4"+secret), dateStampOf(r))
	k = hmacSHA256Test(k, "us-east-1")
	k = hmacSHA256Test(k, "s3")
	k = hmacSHA256Test(k, "aws4_request")
	want := hex.EncodeToString(hmacSHA256Test(k, stringToSign))
	if !hmac.Equal([]byte(want), []byte(f["Signature"])) {
	}
	return hmac.Equal([]byte(want), []byte(f["Signature"]))
}

func dateStampOf(r *http.Request) string {
	d := r.Header.Get("x-amz-date")
	if len(d) >= 8 {
		return d[:8]
	}
	return ""
}

func hmacSHA256Test(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	_, _ = h.Write([]byte(data))
	return h.Sum(nil)
}

// awsEncode 按 AWS SigV4 规则编码；encodeSlash=false 时保留 '/'。
func awsEncode(s string, encodeSlash bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9',
			c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		case c == '/' && !encodeSlash:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func canonicalQuery(u *url.URL) string {
	vals := u.Query()
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		vs := append([]string(nil), vals[k]...)
		sort.Strings(vs)
		for _, v := range vs {
			parts = append(parts, awsEncode(k, true)+"="+awsEncode(v, true))
		}
	}
	return strings.Join(parts, "&")
}
