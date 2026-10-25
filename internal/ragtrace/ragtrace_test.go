package ragtrace

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func newRouter(t *testing.T) (*gin.Engine, *gin.RouterGroup) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(Middleware())
	return r, g
}

func TestMiddlewareUsesIncomingID(t *testing.T) {
	r, g := newRouter(t)
	var gotCtx, gotGin string
	g.GET("/echo", func(c *gin.Context) {
		gotCtx = FromContext(c.Request.Context())
		gotGin = FromGin(c)
		c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/echo", nil)
	req.Header.Set(Header, "gateway-abc.123")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if got := w.Header().Get(Header); got != "gateway-abc.123" {
		t.Fatalf("响应头 = %q", got)
	}
	if gotCtx != "gateway-abc.123" || gotGin != "gateway-abc.123" {
		t.Fatalf("上下文 ctx=%q gin=%q", gotCtx, gotGin)
	}
}

func TestMiddlewareGeneratesID(t *testing.T) {
	r, g := newRouter(t)
	g.GET("/echo", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/echo", nil))

	id := w.Header().Get(Header)
	if len(id) != 32 {
		t.Fatalf("自动生成的 ID 长度 = %d (%q)", len(id), id)
	}
}

func TestMiddlewareRejectsInvalidIncomingID(t *testing.T) {
	cases := []string{
		"bad id with spaces",
		"x\ny",
		strings.Repeat("a", maxLen+1),
		"中文",
	}
	for _, in := range cases {
		r, g := newRouter(t)
		g.GET("/echo", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		req := httptest.NewRequest(http.MethodGet, "/api/v1/echo", nil)
		req.Header.Set(Header, in)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		got := w.Header().Get(Header)
		if got == in || got == "" {
			t.Fatalf("非法输入 %q 未被替换（响应 %q）", in, got)
		}
	}
}

func TestSanitize(t *testing.T) {
	ok := []string{"abc", "A-1_2.3:4", strings.Repeat("a", maxLen)}
	for _, s := range ok {
		if sanitize(s) != s {
			t.Fatalf("应放行 %q", s)
		}
	}
	if sanitize(" a b ") != "" || sanitize("") != "" || sanitize("a/b") != "" {
		t.Fatal("应拒绝空白 / 斜杠等字符")
	}
}
