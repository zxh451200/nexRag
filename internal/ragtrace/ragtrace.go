// Package ragtrace 给业务路由加请求 ID（X-Request-Id）贯穿：响应头 + gin/请求上下文。
//
// 框架区（core/middleware）没有 RequestID，且 core.Option 不暴露「注入全局中间件」的口子
// （见 internal/deploy/rag/框架改进需求.md 的 R1）。这里按 AGENTS §2 的扩展点思路，在用户区
// 提供最小实现：各业务模块的 Register 里调用 Install / InstallPublic，用 sync.Once 保证只挂一次。
//
// 注意：gin 的 RouterGroup 是共享的（core/router.go 把所有模块注册到同一个 protected group），
// 因此谁先调用 Install，谁就把中间件挂到该 group 后续注册的所有路由上。所有业务模块都调用一次，
// 即可覆盖全部业务路由；框架区模块（在业务模块之前注册）不受影响。
package ragtrace

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// Header 是请求 ID 的 HTTP 头名（请求可自带，响应必定回写）。
const Header = "X-Request-Id"

// maxLen 是外部传入 ID 的最大长度；超长视为非法并重新生成。
const maxLen = 128

type ctxKey struct{}

var (
	protectedOnce sync.Once
	publicOnce    sync.Once
)

// Install 把中间件挂到受保护路由组（/api/v1，需登录）。重复调用只生效一次。
func Install(r *gin.RouterGroup) {
	if r == nil {
		return
	}
	protectedOnce.Do(func() { r.Use(Middleware()) })
}

// InstallPublic 把中间件挂到匿名路由组（/api/v1，不要求登录）。重复调用只生效一次。
func InstallPublic(r *gin.RouterGroup) {
	if r == nil {
		return
	}
	publicOnce.Do(func() { r.Use(Middleware()) })
}

// Middleware 读取或生成请求 ID，写入响应头与上下文。
func Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := sanitize(c.GetHeader(Header))
		if id == "" {
			id = newID()
		}
		c.Set(Header, id)
		c.Writer.Header().Set(Header, id)
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), ctxKey{}, id))
		c.Next()
	}
}

// FromGin 取当前请求 ID（未挂中间件时返回空串）。
func FromGin(c *gin.Context) string {
	if c == nil {
		return ""
	}
	if v, ok := c.Get(Header); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return FromContext(c.Request.Context())
}

// FromContext 从标准 context 取请求 ID。
func FromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if s, ok := ctx.Value(ctxKey{}).(string); ok {
		return s
	}
	return ""
}

// newID 生成 16 字节随机数的 hex（32 字符）。crypto/rand 失败时退化为时间戳 hex，保证非空。
func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return "t" + time.Now().UTC().Format("20060102150405.000000000")
}

// sanitize 校验外部传入的 ID：允许字母 / 数字 / '-' / '_' / '.' / ':'，长度 1..128。
// 不符合时返回空串（调用方重新生成），避免把任意内容回写进响应头或日志。
func sanitize(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > maxLen {
		return ""
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '-', c == '_', c == '.', c == ':':
		default:
			return ""
		}
	}
	return s
}
