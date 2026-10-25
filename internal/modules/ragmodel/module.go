package ragmodel

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"nextrag--git/core"

	"nextrag--git/internal/ragtrace"
)

// 与 internal/modules/modules.go 里的空导入配合：init 注册，main.go 不用再改。
func init() { core.RegisterBuiltin(module{}) }

type module struct{}

func (module) Name() string { return "ragmodel" }

// 建表不用写代码：migrations/business/<引擎>/003_ragmodel.sql 由框架迁移运行器在启动时自动执行（重启服务即可）。

// Seed 种入菜单与按钮权限（setup.Seeder，初始化向导 / init 时），幂等。
func (module) Seed(db *gorm.DB) error { return seedMenus(db) }

// SeedOnStartup 每次启动补齐缺失的菜单（setup.StartupSeeder）；已齐全时只有一次查询。
func (module) SeedOnStartup(db *gorm.DB) error { return seedMenus(db) }

// Register 注册路由（/api/v1 下，默认要求登录），权限码 ragmodel:list / ragmodel:edit / ragmodel:delete。
func (module) Register(r *gin.RouterGroup, d *core.Deps) {
	ragtrace.Install(r)
	ragtrace.InstallPublic(d.Public)
	h := NewHandler(NewService(d.DB))
	r.GET("/ragmodels", core.Perm("ragmodel:list"), h.List)
	r.GET("/ragmodels/:id", core.Perm("ragmodel:list"), h.Get)
	r.POST("/ragmodels", core.Perm("ragmodel:edit"), h.Create)
	r.PUT("/ragmodels/:id", core.Perm("ragmodel:edit"), h.Update)
	r.DELETE("/ragmodels/:id", core.Perm("ragmodel:delete"), h.Delete)
	r.DELETE("/ragmodels", core.Perm("ragmodel:delete"), h.DeleteBatch)
	r.POST("/ragmodels/:id/test", core.Perm("ragmodel:list"), h.Test)
	// Embedding Profile（独立接入配置）：列表 / 详情读，增删改走审计。
	r.GET("/ragmodels/embedding-profiles", core.Perm("ragmodel:list"), h.ProfileList)
	r.GET("/ragmodels/embedding-profiles/:pid", core.Perm("ragmodel:list"), h.ProfileGet)
	r.POST("/ragmodels/embedding-profiles", core.Perm("ragmodel:edit"), audit("create"), h.ProfileCreate)
	r.PUT("/ragmodels/embedding-profiles/:pid", core.Perm("ragmodel:edit"), audit("update"), h.ProfileUpdate)
	r.DELETE("/ragmodels/embedding-profiles/:pid", core.Perm("ragmodel:delete"), audit("delete"), h.ProfileDelete)
}
