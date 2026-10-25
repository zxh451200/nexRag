// Package ragstore 提供对象存储抽象：本地文件系统与 S3 兼容（SigV4，path-style）两种实现。
//
// 约定：Kind ∈ {"", "off", "local", "s3"}；"off" / 空表示未启用，New 返回 (nil, nil)，
// 调用方按 nil 处理（即降级为不落盘）。Config.Prefix 是对象键的业务前缀，由调用方拼接
// （本包不自动追加）；Config.LocalDir 是 local 实现的根目录（默认 data/objects）。
package ragstore

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Object 是对象存储里的一个对象（List 的结果）。
type Object struct {
	Key        string
	Size       int64
	ModifiedAt time.Time
}

// Store 是对象存储抽象。
type Store interface {
	Put(ctx context.Context, key string, data []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	Stat(ctx context.Context, key string) (int64, error)
	Delete(ctx context.Context, key string) error
	PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error)
	// List 返回 key 以 prefix 开头的对象；按 key 升序。local 与 s3 均实现。
	List(ctx context.Context, prefix string) ([]Object, error)
}

// Config 是对象存储配置。
type Config struct {
	Kind         string
	Endpoint     string
	Region       string
	Bucket       string
	AccessKey    string
	SecretKey    string
	SessionToken string
	Prefix       string
	LocalDir     string
	AllowPrivate bool
}

const (
	// defaultLocalDir 是 local 实现的默认根目录。
	defaultLocalDir = "data/objects"
	// defaultRegion 是 S3 签名的默认 region。
	defaultRegion = "us-east-1"
)

// ErrInvalidKey 表示对象键非法（空、绝对路径或含 ".." 段）。
var ErrInvalidKey = errors.New("ragstore: invalid object key")

// ErrNotFound 表示对象不存在。
var ErrNotFound = errors.New("ragstore: object not found")

// FromEnv 从 NEXRAG_OBJSTORE_* 环境变量读取配置（Kind 默认 off、LocalDir 默认 data/objects）。
func FromEnv() Config {
	return Config{
		Kind:         envStr("NEXRAG_OBJSTORE_KIND", "off"),
		Endpoint:     envStr("NEXRAG_OBJSTORE_ENDPOINT", ""),
		Region:       envStr("NEXRAG_OBJSTORE_REGION", ""),
		Bucket:       envStr("NEXRAG_OBJSTORE_BUCKET", ""),
		AccessKey:    envStr("NEXRAG_OBJSTORE_ACCESS_KEY", ""),
		SecretKey:    envStr("NEXRAG_OBJSTORE_SECRET_KEY", ""),
		SessionToken: envStr("NEXRAG_OBJSTORE_SESSION_TOKEN", ""),
		Prefix:       envStr("NEXRAG_OBJSTORE_PREFIX", ""),
		LocalDir:     envStr("NEXRAG_OBJSTORE_LOCAL_DIR", defaultLocalDir),
		AllowPrivate: envBool("NEXRAG_OBJSTORE_ALLOW_PRIVATE"),
	}
}

// New 按配置创建 Store；Kind 为空或 "off" 时返回 (nil, nil)。
func New(cfg Config) (Store, error) {
	switch strings.ToLower(strings.TrimSpace(cfg.Kind)) {
	case "", "off":
		return nil, nil
	case "local":
		return newLocalStore(cfg.LocalDir), nil
	case "s3":
		return newS3Store(cfg)
	default:
		return nil, fmt.Errorf("ragstore: unknown kind %q", cfg.Kind)
	}
}

func envStr(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return strings.TrimSpace(v)
	}
	return def
}

func envBool(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// checkEndpointHost 校验 S3 endpoint：scheme 仅限 http/https，默认拒绝解析到私网 / 回环 /
// 链路本地地址的目标（SSRF 防护）；allowPrivate=true 时放行（私有化部署 / 测试）。
func checkEndpointHost(endpoint string, allowPrivate bool) error {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil {
		return fmt.Errorf("ragstore: endpoint 非法: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("ragstore: endpoint 必须是 http/https，收到 %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return errors.New("ragstore: endpoint 缺少主机名")
	}
	if allowPrivate {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedIP(ip) {
			return fmt.Errorf("ragstore: endpoint %s 属于私网/回环/链路本地，已拦截（可设 AllowPrivate 放行）", host)
		}
		return nil
	}
	lower := strings.ToLower(strings.TrimSuffix(host, "."))
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") {
		return fmt.Errorf("ragstore: 不允许访问 %s", host)
	}
	ips, err := net.DefaultResolver.LookupIP(context.Background(), "ip", host)
	if err != nil {
		return nil // 解析失败：交由运行时网络错误处理，避免启动期因 DNS 不可用而拒服务
	}
	for _, ip := range ips {
		if !isBlockedIP(ip) {
			return nil
		}
	}
	return fmt.Errorf("ragstore: %s 解析到的地址均属于私网/回环/链路本地，已拦截", host)
}

// isBlockedIP 判断 IP 是否属于禁止访问的地址段（含 169.254.169.254 云元数据）。
func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 0 {
			return true
		}
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 { // 100.64.0.0/10 CGNAT
			return true
		}
	}
	return false
}

// newHTTPClient 返回对象存储使用的 HTTP 客户端。
func newHTTPClient() *http.Client {
	return &http.Client{Timeout: 60 * time.Second}
}
