package ragvoice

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

func (module) Name() string { return "ragvoice" }

// 建表不用写代码：migrations/business/<引擎>/010_ragvoice.sql 由框架迁移运行器在启动时自动执行。

// Seed 种入菜单与按钮权限（setup.Seeder）。
func (module) Seed(db *gorm.DB) error { return seedMenus(db) }

// SeedOnStartup 每次启动补齐缺失的菜单（setup.StartupSeeder）。
func (module) SeedOnStartup(db *gorm.DB) error { return seedMenus(db) }

// audit 在请求时取 logmod.Default()（业务模块 init 早于内置模块，不能在 Register 里缓存）。
func audit(module, typ string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if svc := logmod.Default(); svc != nil {
			svc.Middleware(module, typ)(c)
			return
		}
		c.Next()
	}
}

// Register 注册路由（/api/v1 下，默认要求登录）：权限码 ragvoice:list/edit/delete。
func (module) Register(r *gin.RouterGroup, d *core.Deps) {
	ragtrace.Install(r)
	ragtrace.InstallPublic(d.Public)
	h := NewHandler(NewService(d.DB))

	r.GET("/ragvoices/profiles", core.Perm("ragvoice:list"), h.List)
	r.POST("/ragvoices/profiles", core.Perm("ragvoice:edit"), audit("ragvoice", "create"), h.Create)
	r.DELETE("/ragvoices/profiles", core.Perm("ragvoice:delete"), audit("ragvoice", "delete"), h.DeleteBatch)
	r.GET("/ragvoices/profiles/:id", core.Perm("ragvoice:list"), h.Get)
	r.PUT("/ragvoices/profiles/:id", core.Perm("ragvoice:edit"), audit("ragvoice", "update"), h.Update)
	r.DELETE("/ragvoices/profiles/:id", core.Perm("ragvoice:delete"), audit("ragvoice", "delete"), h.Delete)

	r.POST("/ragvoices/transcribe", core.Perm("ragvoice:edit"), audit("ragvoice", "transcribe"), h.Transcribe)
	r.POST("/ragvoices/speech", core.Perm("ragvoice:edit"), audit("ragvoice", "speech"), h.Speech)
}
