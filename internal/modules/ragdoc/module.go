package ragdoc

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

func (module) Name() string { return "ragdoc" }

// 建表由 migrations/business/<引擎>/002_ragdoc.sql 在启动时自动执行。

// Seed 种入菜单与按钮权限。
func (module) Seed(db *gorm.DB) error { return seedMenus(db) }

// SeedOnStartup 每次启动补齐缺失的菜单。
func (module) SeedOnStartup(db *gorm.DB) error { return seedMenus(db) }

// audit 请求时再取 logmod.Default()，避免在 Register 里缓存（业务模块 init 早于内置模块）。
func audit(typ string) gin.HandlerFunc {
	return func(c *gin.Context) {
		logmod.Default().Middleware("ragdoc", typ)(c)
	}
}

// Register 注册路由（/api/v1 下，默认要求登录）。
func (module) Register(r *gin.RouterGroup, d *core.Deps) {
	ragtrace.Install(r)
	ragtrace.InstallPublic(d.Public)
	h := NewHandler(NewService(d.DB))
	r.GET("/ragdocs", core.Perm("ragdoc:list"), h.List)
	r.GET("/ragdocs/:id", core.Perm("ragdoc:list"), h.Get)
	r.GET("/ragdocs/:id/chunks", core.Perm("ragdoc:list"), h.Chunks)
	r.GET("/ragdocs/:id/text", core.Perm("ragdoc:list"), h.GetText)
	r.PUT("/ragdocs/:id/text", core.Perm("ragdoc:edit"), audit("update"), h.SaveText)
	r.POST("/ragdocs", core.Perm("ragdoc:edit"), h.Create)
	r.POST("/ragdocs/multi-image", core.Perm("ragdoc:edit"), audit("create"), h.CreateMultiImage)
	r.PUT("/ragdocs/:id", core.Perm("ragdoc:edit"), h.Update)
	r.POST("/ragdocs/:id/refresh", core.Perm("ragdoc:edit"), h.Refresh)
	r.DELETE("/ragdocs/:id", core.Perm("ragdoc:delete"), h.Delete)
	r.DELETE("/ragdocs", core.Perm("ragdoc:delete"), h.DeleteBatch)

	// 对象存储 + 分片上传（静态段 upload / upload-init 与 :id 参数段共存，gin 静态优先）
	r.POST("/ragdocs/upload-init", core.Perm("ragdoc:edit"), audit("create"), h.UploadInit)
	r.PATCH("/ragdocs/upload/:uploadId", core.Perm("ragdoc:edit"), audit("create"), h.UploadPatch)
	r.HEAD("/ragdocs/upload/:uploadId", core.Perm("ragdoc:list"), h.UploadHead)
	r.DELETE("/ragdocs/upload/:uploadId", core.Perm("ragdoc:edit"), audit("delete"), h.UploadDelete)
	r.GET("/ragdocs/:id/download", core.Perm("ragdoc:list"), h.Download)
	r.GET("/ragdocs/:id/blob", core.Perm("ragdoc:list"), h.Blob)

	// 文档标签（静态段与 :id 段共存，gin 静态优先）
	r.GET("/ragdocs/:id/tags", core.Perm("ragdoc:list"), h.ListTags)
	r.POST("/ragdocs/:id/tags", core.Perm("ragdoc:edit"), audit("create"), h.AddTag)
	r.DELETE("/ragdocs/:id/tags", core.Perm("ragdoc:edit"), audit("delete"), h.DeleteTag)

	// 自动标签（启发式，不依赖大模型）：单文档与批量
	r.POST("/ragdocs/:id/auto-tag", core.Perm("ragdoc:edit"), audit("auto_tag"), h.AutoTag)
	r.POST("/ragdocs/auto-tag", core.Perm("ragdoc:edit"), h.AutoTagBatch)

	// QA 对
	r.GET("/ragdocs/qa-pairs", core.Perm("ragdoc:list"), h.ListQAPairs)
	r.POST("/ragdocs/qa-pairs", core.Perm("ragdoc:edit"), audit("create"), h.CreateQAPair)
	r.PUT("/ragdocs/qa-pairs/:id", core.Perm("ragdoc:edit"), audit("update"), h.UpdateQAPair)
	r.DELETE("/ragdocs/qa-pairs/:id", core.Perm("ragdoc:edit"), audit("delete"), h.DeleteQAPair)

	// 标注
	r.GET("/ragdocs/annotations", core.Perm("ragdoc:list"), h.ListAnnotations)
	r.POST("/ragdocs/annotations", core.Perm("ragdoc:edit"), audit("create"), h.CreateAnnotation)
	r.PUT("/ragdocs/annotations/:id", core.Perm("ragdoc:edit"), audit("update"), h.UpdateAnnotation)
	r.DELETE("/ragdocs/annotations/:id", core.Perm("ragdoc:edit"), audit("delete"), h.DeleteAnnotation)

	// 数据源
	r.GET("/ragdocs/sync-sources", core.Perm("ragdoc:list"), h.ListSyncSources)
	r.POST("/ragdocs/sync-sources", core.Perm("ragdoc:edit"), audit("create"), h.CreateSyncSource)
	r.PUT("/ragdocs/sync-sources/:id", core.Perm("ragdoc:edit"), audit("update"), h.UpdateSyncSource)
	r.DELETE("/ragdocs/sync-sources/:id", core.Perm("ragdoc:edit"), audit("delete"), h.DeleteSyncSource)
	r.POST("/ragdocs/sync-sources/:id/run", core.Perm("ragdoc:edit"), audit("run"), h.RunSyncSource)
	r.DELETE("/ragdocs/qa-pairs", core.Perm("ragdoc:delete"), audit("delete"), h.DeleteQAPairsBatch)
	r.DELETE("/ragdocs/annotations", core.Perm("ragdoc:delete"), audit("delete"), h.DeleteAnnotationsBatch)
	r.DELETE("/ragdocs/sync-sources", core.Perm("ragdoc:delete"), audit("delete"), h.DeleteSyncSourcesBatch)
}
