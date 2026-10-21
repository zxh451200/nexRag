package ragdoc

import (
	"testing"

	"github.com/gin-gonic/gin"

	"nextrag--git/core"
)

// TestUploadRoutesRegistered 验证新增的 upload / download / blob 路由注册不 panic 且已挂载
// （静态段 upload / upload-init 与参数段 :id 同级共存，gin 静态优先）。
func TestUploadRoutesRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	e := gin.New()
	g := e.Group("/api/v1")
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("route registration panicked: %v", r)
		}
	}()
	module{}.Register(g, &core.Deps{})

	got := map[string]bool{}
	for _, ri := range e.Routes() {
		got[ri.Method+" "+ri.Path] = true
	}
	for _, want := range []string{
		"POST /api/v1/ragdocs/upload-init",
		"PATCH /api/v1/ragdocs/upload/:uploadId",
		"HEAD /api/v1/ragdocs/upload/:uploadId",
		"DELETE /api/v1/ragdocs/upload/:uploadId",
		"GET /api/v1/ragdocs/:id/download",
		"GET /api/v1/ragdocs/:id/blob",
	} {
		if !got[want] {
			t.Errorf("缺少路由 %s", want)
		}
	}
}
