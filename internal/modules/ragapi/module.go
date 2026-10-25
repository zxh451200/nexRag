package ragapi

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"nextrag--git/core"

	"nextrag--git/internal/ragtrace"
	logmod "nextrag--git/modules/log"
)

// 与 internal/modules/modules.go 的空导入配合：init 注册，main.go 不用改。
func init() { core.RegisterBuiltin(module{}) }

type module struct{}

func (module) Name() string { return "ragapi" }

// 建表由 migrations/business/<引擎>/007_ragapi.sql 在启动时自动执行。

// Seed 种入菜单与按钮权限。
func (module) Seed(db *gorm.DB) error { return seedMenus(db) }

// SeedOnStartup 每次启动补齐缺失的菜单。
func (module) SeedOnStartup(db *gorm.DB) error { return seedMenus(db) }

// audit 写操作审计：请求时再取 logmod.Default()，避免拿到 nil。
func audit(name, typ string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if s := logmod.Default(); s != nil {
			s.Middleware(name, typ)(c)
			return
		}
		c.Next()
	}
}

// Register：控制面在受保护组 r（要求登录）；对外 OpenAI 兼容端点在 d.Public（匿名）。
// 对外完整前缀是 /api/v1/v1（模块路由挂在 /api/v1 下的 /v1），详见 README.md。
func (module) Register(r *gin.RouterGroup, d *core.Deps) {
	ragtrace.Install(r)
	ragtrace.InstallPublic(d.Public)
	h := NewHandler(NewService(d.DB))

	// API Key 控制面
	r.GET("/ragapis/keys", core.Perm("ragapi:list"), h.ListKeys)
	r.GET("/ragapis/keys/:id", core.Perm("ragapi:list"), h.GetKey)
	r.POST("/ragapis/keys", core.Perm("ragapi:edit"), audit("ragapi", "create"), h.CreateKey)
	r.PUT("/ragapis/keys/:id", core.Perm("ragapi:edit"), audit("ragapi", "update"), h.UpdateKey)
	r.POST("/ragapis/keys/:id/rotate", core.Perm("ragapi:edit"), audit("ragapi", "rotate"), h.RotateKey)
	r.DELETE("/ragapis/keys/:id", core.Perm("ragapi:delete"), audit("ragapi", "delete"), h.DeleteKey)
	r.DELETE("/ragapis/keys", core.Perm("ragapi:delete"), audit("ragapi", "delete"), h.DeleteKeys)

	// 用量
	r.GET("/ragapis/usage", core.Perm("ragapi:list"), h.Usage)

	// 配额
	r.GET("/ragapis/quotas", core.Perm("ragapi:list"), h.ListQuotas)
	r.GET("/ragapis/quotas/:id", core.Perm("ragapi:list"), h.GetQuota)
	r.POST("/ragapis/quotas", core.Perm("ragapi:edit"), audit("ragapi", "create"), h.CreateQuota)
	r.PUT("/ragapis/quotas/:id", core.Perm("ragapi:edit"), audit("ragapi", "update"), h.UpdateQuota)
	r.DELETE("/ragapis/quotas/:id", core.Perm("ragapi:delete"), audit("ragapi", "delete"), h.DeleteQuota)

	// 对外 OpenAI 兼容端点（匿名，Bearer key 鉴权）
	pub := d.Public
	pub.GET("/v1/models", h.Models)
	pub.POST("/v1/chat/completions", h.ChatCompletions)
	pub.POST("/v1/embeddings", h.Embeddings)
	pub.POST("/v1/rerank", h.Rerank)
}
