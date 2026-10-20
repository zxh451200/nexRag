package ragapp

import (
	"testing"

	"github.com/gin-gonic/gin"

	"nextrag--git/core"
)

func TestRegisterRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	e := gin.New()
	api := e.Group("/api/v1")
	r := api.Group("", func(c *gin.Context) {})
	d := &core.Deps{Public: api}
	defer func() {
		if rec := recover(); rec != nil {
			t.Fatalf("register panic: %v", rec)
		}
	}()
	module{}.Register(r, d)
	t.Log("routes:", len(e.Routes()))
	for _, rt := range e.Routes() {
		t.Log(rt.Method, rt.Path)
	}
}
