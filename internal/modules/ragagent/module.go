package ragagent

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

func (module) Name() string { return "ragagent" }

// 建表不用写代码：migrations/business/<引擎>/009_ragagent.sql 由框架迁移运行器在启动时自动执行。

// Seed 种入菜单与按钮权限（setup.Seeder），幂等。
func (module) Seed(db *gorm.DB) error { return seedMenus(db) }

// SeedOnStartup 每次启动补齐缺失的菜单（setup.StartupSeeder）。
func (module) SeedOnStartup(db *gorm.DB) error { return seedMenus(db) }

// audit 请求时再取 logmod.Default()，避免在 Register 里缓存（业务模块 init 早于内置模块）。
func audit(typ string) gin.HandlerFunc {
	return func(c *gin.Context) {
		logmod.Default().Middleware("Agent管理", typ)(c)
	}
}

// Register 注册路由（/api/v1 下，默认要求登录），权限码 ragagent:list / ragagent:edit / ragagent:delete。
func (module) Register(r *gin.RouterGroup, d *core.Deps) {
	ragtrace.Install(r)
	ragtrace.InstallPublic(d.Public)
	h := NewHandler(NewService(d.DB))

	// 工具（静态段先于 :id 注册）
	r.GET("/ragagents/tools", core.Perm("ragagent:list"), h.ListTools)
	r.POST("/ragagents/tools", core.Perm("ragagent:edit"), audit("create"), h.CreateTool)
	r.GET("/ragagents/tools/:id", core.Perm("ragagent:list"), h.GetTool)
	r.PUT("/ragagents/tools/:id", core.Perm("ragagent:edit"), audit("update"), h.UpdateTool)
	r.DELETE("/ragagents/tools/:id", core.Perm("ragagent:delete"), audit("delete"), h.DeleteTool)
	r.POST("/ragagents/tools/:id/test", core.Perm("ragagent:edit"), audit("test"), h.TestTool)

	// 工具市场（内置模板列表 + 一键安装，静态段先于 /ragagents/:id 注册）
	r.GET("/ragagents/tool-market", core.Perm("ragagent:list"), h.ListToolMarket)
	r.POST("/ragagents/tool-market/:key/install", core.Perm("ragagent:edit"), audit("create"), h.InstallToolMarket)

	// Agent
	r.GET("/ragagents", core.Perm("ragagent:list"), h.ListAgents)
	r.POST("/ragagents", core.Perm("ragagent:edit"), audit("create"), h.CreateAgent)
	r.GET("/ragagents/:id", core.Perm("ragagent:list"), h.GetAgent)
	r.PUT("/ragagents/:id", core.Perm("ragagent:edit"), audit("update"), h.UpdateAgent)
	r.DELETE("/ragagents/:id", core.Perm("ragagent:delete"), audit("delete"), h.DeleteAgent)
	r.DELETE("/ragagents", core.Perm("ragagent:delete"), audit("delete"), h.DeleteAgentsBatch)
	r.POST("/ragagents/:id/run", core.Perm("ragagent:edit"), audit("run"), h.RunAgent)
}
