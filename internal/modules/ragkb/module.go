package ragkb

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

func (module) Name() string { return "ragkb" }

// 建表由 migrations/business/<引擎>/001_ragkb.sql 在启动时自动执行。

// Seed 种入菜单与按钮权限（setup.Seeder，初始化向导 / init 时），幂等。
func (module) Seed(db *gorm.DB) error { return seedMenus(db) }

// SeedOnStartup 每次启动补齐缺失的菜单（setup.StartupSeeder）。
func (module) SeedOnStartup(db *gorm.DB) error { return seedMenus(db) }

// audit 在请求时取 logmod.Default()（业务模块 init 早于内置模块，不能在 Register 里缓存）。
func audit(name, typ string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if s := logmod.Default(); s != nil {
			s.Middleware(name, typ)(c)
			return
		}
		c.Next()
	}
}

// Register 注册路由（/api/v1 下，默认要求登录）。
func (module) Register(r *gin.RouterGroup, d *core.Deps) {
	ragtrace.Install(r)
	ragtrace.InstallPublic(d.Public)
	h := NewHandler(NewService(d.DB))
	r.GET("/ragkbs", core.Perm("ragkb:list"), h.List)
	r.GET("/ragkbs/:id", core.Perm("ragkb:list"), h.Get)
	r.POST("/ragkbs", core.Perm("ragkb:edit"), h.Create)
	r.PUT("/ragkbs/:id", core.Perm("ragkb:edit"), h.Update)
	r.POST("/ragkbs/:id/sync", core.Perm("ragkb:edit"), h.Sync)
	r.POST("/ragkbs/:id/retrieve", core.Perm("ragkb:list"), h.Retrieve)
	r.DELETE("/ragkbs/:id", core.Perm("ragkb:delete"), h.Delete)
	r.DELETE("/ragkbs", core.Perm("ragkb:delete"), h.DeleteBatch)

	// 成员 / ACL（读用 ragkb:list，写用 ragkb:edit）
	r.GET("/ragkbs/:id/members", core.Perm("ragkb:list"), h.ListMembers)
	r.POST("/ragkbs/:id/members", core.Perm("ragkb:edit"), audit("ragkb", "create"), h.AddMember)
	r.PUT("/ragkbs/:id/members/:memberId", core.Perm("ragkb:edit"), audit("ragkb", "update"), h.UpdateMember)
	r.DELETE("/ragkbs/:id/members/:memberId", core.Perm("ragkb:edit"), audit("ragkb", "delete"), h.DeleteMember)

	// 审批流（静态段 approvals 与参数段 :id 同级，gin 优先匹配静态段）
	r.GET("/ragkbs/approvals", core.Perm("ragkb:list"), h.ListApprovals)
	r.POST("/ragkbs/approvals", core.Perm("ragkb:edit"), audit("ragkb", "create"), h.SubmitApproval)
	r.POST("/ragkbs/approvals/:id/approve", core.Perm("ragkb:edit"), audit("ragkb", "update"), h.ApproveApproval)
	r.POST("/ragkbs/approvals/:id/reject", core.Perm("ragkb:edit"), audit("ragkb", "update"), h.RejectApproval)

	// 跨租户共享（提供方操作：读用 ragkb:list，写用 ragkb:edit；仅库的所属租户可操作）
	r.GET("/ragkbs/:id/shares", core.Perm("ragkb:list"), h.ListShares)
	r.POST("/ragkbs/:id/shares", core.Perm("ragkb:edit"), audit("ragkb", "create"), h.CreateShare)
	r.DELETE("/ragkbs/:id/shares/:shareId", core.Perm("ragkb:edit"), audit("ragkb", "delete"), h.DeleteShare)

	// 共享给我的库（静态段 shared 与参数段 :id 同级，gin 优先匹配静态段）
	r.GET("/ragkbs/shared", core.Perm("ragkb:list"), h.ListSharedToMe)
}
