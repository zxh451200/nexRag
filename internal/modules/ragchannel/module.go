package ragchannel

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"nextrag--git/core"

	"nextrag--git/internal/raghandoff"
	"nextrag--git/internal/ragtrace"
	logmod "nextrag--git/modules/log"
)

// 与 internal/modules/modules.go 里的空导入配合：init 注册，main.go 不用再改。
func init() { core.RegisterBuiltin(module{}) }

type module struct{}

func (module) Name() string { return "ragchannel" }

// 建表不用写代码：migrations/business/<引擎>/008_ragchannel.sql 由框架迁移运行器在启动时自动执行。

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

// Register 注册路由（/api/v1 下）：渠道 / 绑定 / 消息管理要登录；
// 各 provider 回调注册到 d.Public（匿名）。权限码 ragchannel:list/edit/delete。
func (module) Register(r *gin.RouterGroup, d *core.Deps) {
	ragtrace.Install(r)
	ragtrace.InstallPublic(d.Public)
	svc := NewService(d.DB, d.Cache)
	h := NewHandler(svc)
	// 工单回复回推渠道的能力通过接缝暴露给 ragchat（ragchat 不 import 本包，避免成环）。
	raghandoff.SetChannelSender(svc.DispatchReply)
	raghandoff.SetTicketCloser(svc.NotifyTicketClosed)
	raghandoff.SetDeliveryReader(svc.DeliveryStatuses)
	raghandoff.SetDeliveryResender(svc.ResendDelivery)

	r.GET("/ragchannels", core.Perm("ragchannel:list"), h.List)
	r.POST("/ragchannels", core.Perm("ragchannel:edit"), audit("ragchannel", "create"), h.Create)
	r.DELETE("/ragchannels", core.Perm("ragchannel:delete"), audit("ragchannel", "delete"), h.DeleteBatch)
	r.GET("/ragchannels/:id", core.Perm("ragchannel:list"), h.Get)
	r.PUT("/ragchannels/:id", core.Perm("ragchannel:edit"), audit("ragchannel", "update"), h.Update)
	r.DELETE("/ragchannels/:id", core.Perm("ragchannel:delete"), audit("ragchannel", "delete"), h.Delete)

	r.GET("/ragchannels/:id/bindings", core.Perm("ragchannel:list"), h.ListBindings)
	r.POST("/ragchannels/:id/bindings", core.Perm("ragchannel:edit"), audit("ragchannel", "create"), h.CreateBinding)
	r.PUT("/ragchannels/:id/bindings/:bindingId", core.Perm("ragchannel:edit"), audit("ragchannel", "update"), h.UpdateBinding)
	r.DELETE("/ragchannels/:id/bindings/:bindingId", core.Perm("ragchannel:delete"), audit("ragchannel", "delete"), h.DeleteBinding)

	r.GET("/ragchannels/:id/messages", core.Perm("ragchannel:list"), h.ListMessages)
	r.GET("/ragchannels/:id/messages/:messageId/media", core.Perm("ragchannel:list"), h.MessageMedia)
	r.POST("/ragchannels/:id/send", core.Perm("ragchannel:edit"), audit("ragchannel", "send"), h.Send)
	r.GET("/ragchannels/:id/users", core.Perm("ragchannel:list"), h.ListUsers)
	r.GET("/ragchannels/:id/users/:userId", core.Perm("ragchannel:list"), h.GetUser)
	r.PUT("/ragchannels/:id/users/:userId", core.Perm("ragchannel:edit"), audit("ragchannel", "update"), h.UpdateUser)
	r.DELETE("/ragchannels/:id/users/:userId", core.Perm("ragchannel:edit"), audit("ragchannel", "delete"), h.DeleteUser)
	r.DELETE("/ragchannels/:id/users", core.Perm("ragchannel:delete"), audit("ragchannel", "delete"), h.DeleteUsers)

	// 匿名回调：/api/v1/ragchannels/:id/callback/<provider>
	d.Public.GET("/ragchannels/:id/callback/wecom", h.WecomVerify)
	d.Public.POST("/ragchannels/:id/callback/wecom", h.WecomMessage)
	d.Public.POST("/ragchannels/:id/callback/wechat_mp", h.WechatMessage)
	d.Public.POST("/ragchannels/:id/callback/dingtalk", h.DingtalkMessage)
	d.Public.POST("/ragchannels/:id/callback/feishu", h.FeishuMessage)
	d.Public.POST("/ragchannels/:id/callback/telegram", h.TelegramMessage)
	d.Public.POST("/ragchannels/:id/callback/slack", h.SlackEvent)
}
