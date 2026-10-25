package ragorch

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"nextrag--git/core"

	"nextrag--git/internal/ragtrace"
	logmod "nextrag--git/modules/log"
)

// 与 internal/modules/modules.go 里的空导入配合：init 注册，main.go 不用再改。
func init() { core.RegisterBuiltin(module{}) }

type module struct{}

func (module) Name() string { return "ragorch" }

// 建表不用写代码：migrations/business/<引擎>/005_ragorch.sql 由框架迁移运行器在启动时自动执行（重启服务即可）。

// Seed 种入菜单与按钮权限（setup.Seeder，初始化向导 / init 时），幂等。
func (module) Seed(db *gorm.DB) error { return seedMenus(db) }

// SeedOnStartup 每次启动补齐缺失的菜单（setup.StartupSeeder）；已齐全时只有一次查询。
func (module) SeedOnStartup(db *gorm.DB) error { return seedMenus(db) }

// Register 注册路由（/api/v1 下，默认要求登录），权限码 ragorch:list / ragorch:edit / ragorch:delete。
func (module) Register(r *gin.RouterGroup, d *core.Deps) {
	ragtrace.Install(r)
	ragtrace.InstallPublic(d.Public)
	h := NewHandler(NewService(d.DB))
	r.GET("/ragorches/workflows", core.Perm("ragorch:list"), h.List)
	r.POST("/ragorches/workflows", core.Perm("ragorch:edit"), audit("create"), h.Create)
	r.GET("/ragorches/workflows/:id", core.Perm("ragorch:list"), h.Get)
	r.PUT("/ragorches/workflows/:id", core.Perm("ragorch:edit"), audit("update"), h.Update)
	r.DELETE("/ragorches/workflows/:id", core.Perm("ragorch:delete"), audit("delete"), h.Delete)
	r.DELETE("/ragorches/workflows", core.Perm("ragorch:delete"), audit("delete"), h.DeleteBatch)
	r.POST("/ragorches/workflows/:id/validate", core.Perm("ragorch:edit"), h.Validate)
	r.POST("/ragorches/workflows/:id/run", core.Perm("ragorch:edit"), audit("run"), h.Run)
	r.GET("/ragorches/workflows/:id/runs", core.Perm("ragorch:list"), h.Runs)
	r.GET("/ragorches/runs/:id", core.Perm("ragorch:list"), h.RunDetail)
	// 工作流版本管理：列表 / 详情读，保存 / 发布走审计。
	r.GET("/ragorches/workflows/:id/versions", core.Perm("ragorch:list"), h.ListVersions)
	r.POST("/ragorches/workflows/:id/versions", core.Perm("ragorch:edit"), audit("create"), h.CreateVersion)
	r.GET("/ragorches/workflows/:id/versions/:vid", core.Perm("ragorch:list"), h.GetVersion)
	r.POST("/ragorches/workflows/:id/versions/:vid/publish", core.Perm("ragorch:edit"), audit("publish"), h.PublishVersion)

	// 触发器（定时 / Webhook / 事件）
	registerTriggerRoutes(r, d, h)
	startTriggerEngine(d.DB, d.Log, d.OnClose)
}

// audit 请求时再取 log.Default()（业务模块的 init 早于内置模块，Register 时缓存会拿到 nil）。
func audit(typ string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if svc := logmod.Default(); svc != nil {
			svc.Middleware("ragorch", typ)(c)
			return
		}
		c.Next()
	}
}
