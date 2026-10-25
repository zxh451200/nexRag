package ragstore

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// s3Store 是 S3 兼容对象存储实现：一律 path-style（https://endpoint/bucket/key），
// 请求用 AWS SigV4 签名，PresignGet 用 query 串签名（UNSIGNED-PAYLOAD）。
type s3Store struct {
	endpoint     string // scheme://host[:port]，无尾斜杠
	region       string
	bucket       string
	accessKey    string
	secretKey    string
	sessionToken string
	client       *http.Client
	now          func() time.Time
}

func newS3Store(cfg Config) (*s3Store, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if endpoint == "" {
		return nil, errors.New("ragstore: s3 需要 endpoint")
	}
	if err := checkEndpointHost(endpoint, cfg.AllowPrivate); err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.AccessKey) == "" || strings.TrimSpace(cfg.SecretKey) == "" {
		return nil, errors.New("ragstore: s3 需要 accessKey / secretKey")
	}
	bucket := strings.TrimSpace(cfg.Bucket)
	if bucket == "" {
		return nil, errors.New("ragstore: s3 需要 bucket")
	}
	region := strings.TrimSpace(cfg.Region)
	if region == "" {
		region = defaultRegion
	}
	return &s3Store{
		endpoint:     endpoint,
		region:       region,
		bucket:       bucket,
		accessKey:    strings.TrimSpace(cfg.AccessKey),
		secretKey:    strings.TrimSpace(cfg.SecretKey),
		sessionToken: strings.TrimSpace(cfg.SessionToken),
		client:       newHTTPClient(),
		now:          func() time.Time { return time.Now().UTC() },
	}, nil
}

// objectURL 生成 path-style 的对象 URL。
func (s *s3Store) objectURL(key string) string {
	k := strings.TrimPrefix(strings.TrimSpace(key), "/")
	return s.endpoint + "/" + s.bucket + "/" + escapeKeyPath(k)
}

// escapeKeyPath 按段对对象键做 AWS 百分号编码，保留 '/' 作为分隔符。
func escapeKeyPath(key string) string {
	segs := strings.Split(key, "/")
	for i, seg := range segs {
		segs[i] = awsURIEncode(seg, true)
	}
	return strings.Join(segs, "/")
}

func (s *s3Store) do(req *http.Request) (*http.Response, error) {
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	return resp, nil
}

func drainClose(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
}

// Put 写入对象：先 PUT（签 x-amz-content-sha256 = hex(sha256(body))），再 HEAD 校验存在。
func (s *s3Store) Put(ctx context.Context, key string, data []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, s.objectURL(key), bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	s.sign(req, hexSHA256(data))
	resp, err := s.do(req)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		drainClose(resp)
		return fmt.Errorf("ragstore: s3 PUT 失败 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	drainClose(resp)
	// Put 后校验：HEAD 确认对象确实存在。
	if _, err := s.Stat(ctx, key); err != nil {
		return fmt.Errorf("ragstore: s3 PUT 后 HEAD 校验失败: %w", err)
	}
	return nil
}

// Get 读取对象字节。
func (s *s3Store) Get(ctx context.Context, key string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.objectURL(key), nil)
	if err != nil {
		return nil, err
	}
	s.sign(req, hexSHA256(nil))
	resp, err := s.do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		drainClose(resp)
		return nil, ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("ragstore: s3 GET 失败 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return io.ReadAll(resp.Body)
}

// Stat 返回对象字节数（HEAD）。
func (s *s3Store) Stat(ctx context.Context, key string) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, s.objectURL(key), nil)
	if err != nil {
		return 0, err
	}
	s.sign(req, hexSHA256(nil))
	resp, err := s.do(req)
	if err != nil {
		return 0, err
	}
	drainClose(resp)
	if resp.StatusCode == http.StatusNotFound {
		return 0, ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("ragstore: s3 HEAD 失败 HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength >= 0 {
		return resp.ContentLength, nil
	}
	if v := resp.Header.Get("Content-Length"); v != "" {
		if n, perr := strconv.ParseInt(v, 10, 64); perr == nil {
			return n, nil
		}
	}
	return 0, nil
}

// Delete 删除对象；404 视为成功（幂等）。
func (s *s3Store) Delete(ctx context.Context, key string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, s.objectURL(key), nil)
	if err != nil {
		return err
	}
	s.sign(req, hexSHA256(nil))
	resp, err := s.do(req)
	if err != nil {
		return err
	}
	drainClose(resp)
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("ragstore: s3 DELETE 失败 HTTP %d", resp.StatusCode)
	}
	return nil
}

// List 用 S3 ListObjectsV2 列举对象（path-style，自动翻页，最多 10 页 / 10000 条）。
// 需要桶权限包含 s3:ListBucket；缺失时返回 HTTP 403 错误（由调用方降级处理）。
func (s *s3Store) List(ctx context.Context, prefix string) ([]Object, error) {
	out := []Object{}
	token := ""
	for page := 0; page < 10; page++ {
		q := url.Values{}
		q.Set("list-type", "2")
		q.Set("max-keys", "1000")
		if prefix != "" {
			q.Set("prefix", prefix)
		}
		if token != "" {
			q.Set("continuation-token", token)
		}
		u := s.endpoint + "/" + s.bucket + "?" + q.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		s.sign(req, hexSHA256(nil))
		resp, err := s.do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			drainClose(resp)
			return nil, fmt.Errorf("ragstore: s3 LIST 失败 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		var res s3ListResult
		dec := xml.NewDecoder(io.LimitReader(resp.Body, 8<<20))
		derr := dec.Decode(&res)
		drainClose(resp)
		if derr != nil {
			return nil, fmt.Errorf("ragstore: s3 LIST 响应解析失败: %w", derr)
		}
		for _, c := range res.Contents {
			t, _ := time.Parse(time.RFC3339, c.LastModified)
			if t.IsZero() {
				t, _ = time.Parse("2006-01-02T15:04:05.000Z", c.LastModified)
			}
			out = append(out, Object{Key: c.Key, Size: c.Size, ModifiedAt: t.UTC()})
		}
		if !res.IsTruncated || res.NextContinuationToken == "" {
			break
		}
		token = res.NextContinuationToken
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

type s3ListResult struct {
	Contents []struct {
		Key          string `xml:"Key"`
		Size         int64  `xml:"Size"`
		LastModified string `xml:"LastModified"`
	} `xml:"Contents"`
	IsTruncated           bool   `xml:"IsTruncated"`
	NextContinuationToken string `xml:"NextContinuationToken"`
}

// PresignGet 用 SigV4 query 串签名生成可下载 URL（payload hash = UNSIGNED-PAYLOAD）。
func (s *s3Store) PresignGet(_ context.Context, key string, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = time.Hour
	}
	base := s.objectURL(key)
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	now := s.now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	scope := dateStamp + "/" + s.region + "/" + s3Service + "/aws4_request"

	q := u.Query()
	q.Set("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	q.Set("X-Amz-Credential", s.accessKey+"/"+scope)
	q.Set("X-Amz-Date", amzDate)
	q.Set("X-Amz-Expires", strconv.FormatInt(int64(ttl.Seconds()), 10))
	q.Set("X-Amz-SignedHeaders", "host")
	if s.sessionToken != "" {
		q.Set("X-Amz-Security-Token", s.sessionToken)
	}
	u.RawQuery = q.Encode()
	cq := canonicalQueryString(u)

	canonicalURI := awsURIEncode(u.Path, false)
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalRequest := strings.Join([]string{
		http.MethodGet,
		canonicalURI,
		cq,
		"host:" + u.Host + "\n",
		"host",
		"UNSIGNED-PAYLOAD",
	}, "\n")
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		hexSHA256([]byte(canonicalRequest)),
	}, "\n")
	signature := hex.EncodeToString(hmacSHA256(s.signingKey(dateStamp), stringToSign))
	return base + "?" + cq + "&X-Amz-Signature=" + signature, nil
}

const s3Service = "s3"

// sign 就地给 req 加上 x-amz-date / x-amz-content-sha256 / Authorization（SigV4，service=s3）。
func (s *s3Store) sign(req *http.Request, payloadHash string) {
	now := s.now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)

	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	canonHeaders := map[string]string{
		"host":                 host,
		"x-amz-content-sha256": payloadHash,
		"x-amz-date":           amzDate,
	}
	if s.sessionToken != "" {
		req.Header.Set("x-amz-security-token", s.sessionToken)
		canonHeaders["x-amz-security-token"] = s.sessionToken
	}
	names := make([]string, 0, len(canonHeaders))
	for k := range canonHeaders {
		names = append(names, k)
	}
	sort.Strings(names)
	var hb strings.Builder
	for _, k := range names {
		hb.WriteString(k)
		hb.WriteString(":")
		hb.WriteString(strings.TrimSpace(canonHeaders[k]))
		hb.WriteString("\n")
	}
	signedHeaders := strings.Join(names, ";")

	canonicalURI := awsURIEncode(req.URL.Path, false)
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalURI,
		canonicalQueryString(req.URL),
		hb.String(),
		signedHeaders,
		payloadHash,
	}, "\n")

	scope := dateStamp + "/" + s.region + "/" + s3Service + "/aws4_request"
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		hexSHA256([]byte(canonicalRequest)),
	}, "\n")

	signature := hex.EncodeToString(hmacSHA256(s.signingKey(dateStamp), stringToSign))
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+s.accessKey+"/"+scope+
		", SignedHeaders="+signedHeaders+", Signature="+signature)
}

func (s *s3Store) signingKey(dateStamp string) []byte {
	key := hmacSHA256([]byte("AWS4"+s.secretKey), dateStamp)
	key = hmacSHA256(key, s.region)
	key = hmacSHA256(key, s3Service)
	return hmacSHA256(key, "aws4_request")
}

// ---------- SigV4 辅助（与 internal/modules/ragdoc/sync_saas.go 同源） ----------

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}

func hexSHA256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// awsURIEncode 按 AWS SigV4 规则做 RFC3986 百分号编码；encodeSlash=false 时保留 '/'。
func awsURIEncode(s string, encodeSlash bool) string {
	const unreserved = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_.~"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case strings.IndexByte(unreserved, c) >= 0:
			b.WriteByte(c)
		case c == '/' && !encodeSlash:
			b.WriteByte(c)
		default:
			b.WriteString(fmt.Sprintf("%%%02X", c))
		}
	}
	return b.String()
}

// canonicalQueryString 生成 SigV4 规范化查询串：按 key、值排序后 AWS 百分号编码。
func canonicalQueryString(u *url.URL) string {
	values := u.Query()
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		vs := append([]string(nil), values[k]...)
		sort.Strings(vs)
		for _, v := range vs {
			parts = append(parts, awsURIEncode(k, true)+"="+awsURIEncode(v, true))
		}
	}
	return strings.Join(parts, "&")
}
