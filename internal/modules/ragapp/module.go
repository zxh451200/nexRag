package ragapp

import (
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"nextrag--git/core"

	"nextrag--git/core/middleware"
	"nextrag--git/internal/ragtrace"
	logmod "nextrag--git/modules/log"
)

// 与 internal/modules/modules.go 的空导入配合：init 注册，main.go 不用改。
func init() { core.RegisterBuiltin(module{}) }

type module struct{}

func (module) Name() string { return "ragapp" }

// 建表由 migrations/business/<引擎>/006_ragapp.sql 在启动时自动执行。

// Seed 种入菜单与按钮权限（setup.Seeder）。
func (module) Seed(db *gorm.DB) error { return seedMenus(db) }

// SeedOnStartup 每次启动补齐缺失的菜单（setup.StartupSeeder）。
func (module) SeedOnStartup(db *gorm.DB) error { return seedMenus(db) }

// audit 返回写操作审计中间件：请求时再取 logmod.Default()，避免业务模块的 Register
// 早于内置 log 模块设置 Default() 时拿到 nil。
func audit(name, typ string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if s := logmod.Default(); s != nil {
			s.Middleware(name, typ)(c)
			return
		}
		c.Next()
	}
}

// Register 注册路由：管理接口在受保护组 r（要求登录），公开页 / 挂件 / 公开问答注册到 d.Public（匿名）。
func (module) Register(r *gin.RouterGroup, d *core.Deps) {
	ragtrace.Install(r)
	ragtrace.InstallPublic(d.Public)
	h := NewHandler(NewService(d.DB))

	// 应用
	r.GET("/ragapps", core.Perm("ragapp:list"), h.List)
	r.GET("/ragapps/:id", core.Perm("ragapp:list"), h.Get)
	r.POST("/ragapps", core.Perm("ragapp:edit"), audit("ragapp", "create"), h.Create)
	r.PUT("/ragapps/:id", core.Perm("ragapp:edit"), audit("ragapp", "update"), h.Update)
	r.DELETE("/ragapps/:id", core.Perm("ragapp:delete"), audit("ragapp", "delete"), h.Delete)
	r.DELETE("/ragapps", core.Perm("ragapp:delete"), audit("ragapp", "delete"), h.DeleteBatch)

	// 场景模板（三步向导：模板列表 + 按模板一键建库建应用）
	r.GET("/ragapps/templates", core.Perm("ragapp:list"), h.ListTemplates)
	r.POST("/ragapps/templates/:key/apply", core.Perm("ragapp:edit"), audit("ragapp", "create"), h.ApplyTemplate)

	// 发布
	r.POST("/ragapps/:id/publish", core.Perm("ragapp:edit"), audit("ragapp", "publish"), h.Publish)
	r.GET("/ragapps/:id/publishes", core.Perm("ragapp:list"), h.ListPublishes)
	r.DELETE("/ragapps/publishes/:id", core.Perm("ragapp:edit"), audit("ragapp", "unpublish"), h.Unpublish)

	// 合规档案
	r.GET("/ragapps/compliance", core.Perm("ragapp:list"), h.ListCompliance)
	r.POST("/ragapps/compliance", core.Perm("ragapp:edit"), audit("ragapp", "create"), h.CreateCompliance)
	r.GET("/ragapps/compliance/:id", core.Perm("ragapp:list"), h.GetCompliance)
	r.PUT("/ragapps/compliance/:id", core.Perm("ragapp:edit"), audit("ragapp", "update"), h.UpdateCompliance)
	r.DELETE("/ragapps/compliance/:id", core.Perm("ragapp:delete"), audit("ragapp", "delete"), h.DeleteCompliance)

	// 灰度实验
	r.GET("/ragapps/ab-tests", core.Perm("ragapp:list"), h.ListABTests)
	r.POST("/ragapps/ab-tests", core.Perm("ragapp:edit"), audit("ragapp", "create"), h.CreateABTest)
	r.GET("/ragapps/ab-tests/:id", core.Perm("ragapp:list"), h.GetABTest)
	r.PUT("/ragapps/ab-tests/:id", core.Perm("ragapp:edit"), audit("ragapp", "update"), h.UpdateABTest)
	r.DELETE("/ragapps/ab-tests/:id", core.Perm("ragapp:delete"), audit("ragapp", "delete"), h.DeleteABTest)

	// 公开接口（d.Public：/api/v1 下，不要求登录）
	pub := d.Public
	pub.GET("/ragapps/public/widget.js", h.WidgetJS)
	pub.GET("/ragapps/public/:token", h.PublicPage)
	pub.GET("/ragapps/widget.js", h.WidgetJS)
	pub.POST("/ragapps/public/:token/ask",
		middleware.RateLimit(d.Cache, d.Log, "ragapp_public", middleware.ByIP(), 60, time.Minute), h.PublicAsk)
}
