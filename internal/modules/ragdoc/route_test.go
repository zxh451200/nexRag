package ragdoc

import (
	"testing"

	"github.com/gin-gonic/gin"

	"nextrag--git/core"
)

// TestRegisterRoutesNoPanic 验证 /ragdocs 下的静态段（qa-pairs / annotations / sync-sources）
// 与参数段 :id 可以共存、注册不 panic（gin 静态优先）。
func TestRegisterRoutesNoPanic(t *testing.T) {
	gin.SetMode(gin.TestMode)
	e := gin.New()
	g := e.Group("/api/v1")
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("route registration panicked: %v", r)
		}
	}()
	module{}.Register(g, &core.Deps{})
}
