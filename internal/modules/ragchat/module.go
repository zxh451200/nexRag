package ragchat

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"nextrag--git/core"

	"nextrag--git/core/middleware"
	"nextrag--git/internal/modules/ragops"
	"nextrag--git/internal/raghandoff"
	"nextrag--git/internal/ragtrace"
	logmod "nextrag--git/modules/log"
	"nextrag--git/modules/message"
	"nextrag--git/modules/notice"
	"nextrag--git/pkg/idgen"
)

// 与 internal/modules/modules.go 里的空导入配合：init 注册，main.go 不用再改。
func init() { core.RegisterBuiltin(module{}) }

type module struct{}

func (module) Name() string { return "ragchat" }

// 建表由 migrations/business/<引擎>/004_ragchat.sql 在启动时自动执行（重启服务即可）。

// Seed 种入菜单与按钮权限（setup.Seeder），幂等。
func (module) Seed(db *gorm.DB) error { return seedMenus(db) }

// SeedOnStartup 每次启动补齐缺失的菜单（setup.StartupSeeder）；已齐全时只有一次查询。
func (module) SeedOnStartup(db *gorm.DB) error { return seedMenus(db) }

// audit 返回写操作审计中间件：请求时再取 log.Default()（业务模块的 init 早于内置模块，
// 在 Register 里缓存会拿到 nil）。
func audit(name, typ string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if svc := logmod.Default(); svc != nil {
			svc.Middleware(name, typ)(c)
			return
		}
		c.Next()
	}
}

// Register 注册路由（/api/v1 下，默认要求登录），权限码前缀 ragchat:。
func (module) Register(r *gin.RouterGroup, d *core.Deps) {
	ragtrace.Install(r)
	ragtrace.InstallPublic(d.Public)
	svc := NewService(d.DB)
	svc.notify = func(ctx context.Context, appID idgen.ID, question string) {
		ragops.NotifyHandoff(ctx, d.DB, d.Config, d.Log, appID, question)
	}
	// 备注 @ 提及复用框架站内消息中心：铃铛红点、消息页、SSE 实时提醒都已由框架实现。
	msgSvc := message.NewService(d.DB, notice.NewService(d.DB))
	svc.mention = func(ctx context.Context, to []idgen.ID, title, content, link string) error {
		return msgSvc.Send(ctx, to, "business", title, content, link)
	}
	// SLA 超时提醒走同一条消息中心通道：收件人是工单负责人，没有负责人就是能看工单的人。
	svc.reminder = svc.mention
	// 渠道侧的「转人工」通过接缝把提问交给这里建单（ragchannel 不 import ragchat，避免成环）。
	raghandoff.SetTicketCreator(svc.CreateChannelTicket)
	h := NewHandler(svc)
	chatLimiter := middleware.RateLimit(d.Cache, d.Log, "ragchat", middleware.ByUser(), 60, time.Minute)

	// 会话
	r.GET("/ragchats/conversations", core.Perm("ragchat:list"), h.ListConversations)
	r.POST("/ragchats/conversations", core.Perm("ragchat:edit"), audit("ragchat", "create"), h.CreateConversation)
	r.GET("/ragchats/conversations/:id", core.Perm("ragchat:list"), h.GetConversation)
	r.DELETE("/ragchats/conversations/:id", core.Perm("ragchat:delete"), audit("ragchat", "delete"), h.DeleteConversation)

	// 问答 / 反馈 / 转人工
	r.POST("/ragchats/stream", core.Perm("ragchat:edit"), chatLimiter, h.Stream)
	r.POST("/ragchats/messages/:id/feedback", core.Perm("ragchat:edit"), audit("ragchat", "update"), h.Feedback)
	r.POST("/ragchats/conversations/:id/ticket", core.Perm("ragchat:edit"), audit("ragchat", "create"), h.CreateTicket)
	r.GET("/ragchats/tickets", core.Perm("ragchat:list"), h.ListTickets)
	r.PUT("/ragchats/tickets/:id", core.Perm("ragchat:edit"), audit("ragchat", "update"), h.UpdateTicket)
	r.POST("/ragchats/tickets/:id/reply", core.Perm("ragchat:edit"), audit("ragchat", "reply"), h.ReplyTicket)
	r.POST("/ragchats/tickets/:id/claim", core.Perm("ragchat:edit"), audit("ragchat", "claim"), h.ClaimTicket)
	r.POST("/ragchats/tickets/:id/resend", core.Perm("ragchat:edit"), audit("ragchat", "resend"), h.ResendTicket)
	r.POST("/ragchats/sla/scan", core.Perm("ragchat:edit"), audit("ragchat", "sla-scan"), h.ScanSLA)
	r.GET("/ragchats/tickets/:id/notes", core.Perm("ragchat:list"), h.ListTicketNotes)
	r.GET("/ragchats/mention-candidates", core.Perm("ragchat:list"), h.MentionCandidates)
	r.POST("/ragchats/tickets/:id/notes", core.Perm("ragchat:edit"), audit("ragchat", "note"), h.AddTicketNote)
	r.DELETE("/ragchats/tickets/:id/notes/:noteId", core.Perm("ragchat:edit"), audit("ragchat", "note-delete"), h.DeleteTicketNote)

	// 长期记忆（管理接口常开；问答召回 / 落库由 NEXRAG_LONGTERM_MEMORY 控制）
	r.GET("/ragchats/memories", core.Perm("ragchat:list"), h.ListMemories)
	r.POST("/ragchats/memories", core.Perm("ragchat:edit"), audit("ragchat", "create"), h.CreateMemory)
	r.DELETE("/ragchats/memories/:id", core.Perm("ragchat:delete"), audit("ragchat", "delete"), h.DeleteMemory)

	// 提示词模板
	r.GET("/ragchats/prompts", core.Perm("ragchat:list"), h.ListPrompts)
	r.POST("/ragchats/prompts", core.Perm("ragchat:edit"), audit("ragchat", "create"), h.CreatePrompt)
	r.PUT("/ragchats/prompts/:id", core.Perm("ragchat:edit"), audit("ragchat", "update"), h.UpdatePrompt)
	r.DELETE("/ragchats/prompts/:id", core.Perm("ragchat:delete"), audit("ragchat", "delete"), h.DeletePrompt)

	// 归档（会话 / 消息分区归档）
	registerArchiveRoutes(r, h)
	startArchiveTicker(d.DB, d.Log, d.OnClose)
	startSLATicker(d.DB, d.Log, d.OnClose)
}
