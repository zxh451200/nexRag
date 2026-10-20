package ragkb

import (
	"testing"

	"github.com/gin-gonic/gin"

	"nextrag--git/core"
)

// TestRegisterRoutesNoPanic 验证 /ragkbs 下的多个静态段（approvals / shared）
// 与参数段 :id、以及 :id 下的多级静态段（members / shares）可以共存、注册不 panic。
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
