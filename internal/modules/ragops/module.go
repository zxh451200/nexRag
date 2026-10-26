package ragops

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

func (module) Name() string { return "ragops" }

// 建表不用写代码：migrations/business/<引擎>/011_ragops.sql 由框架迁移运行器在启动时自动执行。

// Seed 种入菜单与按钮权限（setup.Seeder），幂等。
func (module) Seed(db *gorm.DB) error { return seedMenus(db) }

// SeedOnStartup 每次启动补齐缺失的菜单（setup.StartupSeeder）。
func (module) SeedOnStartup(db *gorm.DB) error { return seedMenus(db) }

// audit 请求时再取 logmod.Default()，避免在 Register 里缓存。
// 单参数 audit("create") 用默认模块名「RAG运维」；两参数 audit("autorag", "run") 可指定模块名与动作。
func audit(parts ...string) gin.HandlerFunc {
	module, action := "RAG运维", "unknown"
	switch len(parts) {
	case 1:
		action = parts[0]
	case 2:
		module, action = parts[0], parts[1]
	}
	return func(c *gin.Context) {
		logmod.Default().Middleware(module, action)(c)
	}
}

// Register 注册路由（/api/v1 下，默认要求登录），权限码 ragops:list / ragops:edit / ragops:delete。
func (module) Register(r *gin.RouterGroup, d *core.Deps) {
	ragtrace.Install(r)
	ragtrace.InstallPublic(d.Public)
	svc := NewService(d.DB)
	svc.cache, svc.log = d.Cache, d.Log
	svc.smsProv = buildSMSProvider(d.Config, d.Log)
	h := NewHandler(svc)

	// 评测集
	r.GET("/ragops/eval-sets", core.Perm("ragops:list"), h.ListEvalSets)
	r.POST("/ragops/eval-sets", core.Perm("ragops:edit"), audit("create"), h.CreateEvalSet)
	r.DELETE("/ragops/eval-sets", core.Perm("ragops:delete"), audit("delete"), h.DeleteEvalSetsBatch)
	r.GET("/ragops/eval-sets/:id", core.Perm("ragops:list"), h.GetEvalSet)
	r.PUT("/ragops/eval-sets/:id", core.Perm("ragops:edit"), audit("update"), h.UpdateEvalSet)
	r.DELETE("/ragops/eval-sets/:id", core.Perm("ragops:delete"), audit("delete"), h.DeleteEvalSet)

	// 用例
	r.GET("/ragops/eval-sets/:id/cases", core.Perm("ragops:list"), h.ListCases)
	r.POST("/ragops/eval-sets/:id/cases", core.Perm("ragops:edit"), audit("create"), h.CreateCase)
	r.PUT("/ragops/eval-sets/:id/cases/:caseId", core.Perm("ragops:edit"), audit("update"), h.UpdateCase)
	r.DELETE("/ragops/eval-sets/:id/cases/:caseId", core.Perm("ragops:delete"), audit("delete"), h.DeleteCase)

	// 运行评测
	r.POST("/ragops/eval-sets/:id/run", core.Perm("ragops:edit"), audit("run"), h.RunEval)
	r.GET("/ragops/eval-runs", core.Perm("ragops:list"), h.ListEvalRuns)
	r.GET("/ragops/eval-runs/:id", core.Perm("ragops:list"), h.GetEvalRun)

	// 用量
	r.GET("/ragops/usage", core.Perm("ragops:list"), h.Usage)

	// 告警
	r.GET("/ragops/alert-rules", core.Perm("ragops:list"), h.ListAlertRules)
	r.POST("/ragops/alert-rules", core.Perm("ragops:edit"), audit("create"), h.CreateAlertRule)
	r.DELETE("/ragops/alert-rules", core.Perm("ragops:delete"), audit("delete"), h.DeleteAlertRulesBatch)
	r.PUT("/ragops/alert-rules/:id", core.Perm("ragops:edit"), audit("update"), h.UpdateAlertRule)
	r.DELETE("/ragops/alert-rules/:id", core.Perm("ragops:delete"), audit("delete"), h.DeleteAlertRule)
	r.POST("/ragops/alert-rules/:id/evaluate", core.Perm("ragops:edit"), audit("evaluate"), h.EvaluateAlert)
	r.GET("/ragops/alert-events", core.Perm("ragops:list"), h.ListAlertEvents)

	// 知识缺口
	r.GET("/ragops/gaps", core.Perm("ragops:list"), h.ListGaps)
	r.POST("/ragops/gaps", core.Perm("ragops:edit"), audit("create"), h.CreateGap)
	r.POST("/ragops/gaps/analyze", core.Perm("ragops:edit"), audit("analyze"), h.AnalyzeGaps)
	r.PUT("/ragops/gaps/:id", core.Perm("ragops:edit"), audit("update"), h.UpdateGap)
	r.DELETE("/ragops/gaps", core.Perm("ragops:delete"), audit("delete"), h.DeleteGapsBatch)

	// 批量问答
	r.GET("/ragops/batch-jobs", core.Perm("ragops:list"), h.ListBatchJobs)
	r.POST("/ragops/batch-jobs", core.Perm("ragops:edit"), audit("create"), h.CreateBatchJob)
	r.GET("/ragops/batch-jobs/:id", core.Perm("ragops:list"), h.GetBatchJob)
	r.DELETE("/ragops/batch-jobs/:id", core.Perm("ragops:delete"), audit("delete"), h.DeleteBatchJob)
	r.POST("/ragops/batch-jobs/:id/run", core.Perm("ragops:edit"), audit("run"), h.RunBatchJob)
	r.GET("/ragops/batch-jobs/:id/export", core.Perm("ragops:list"), h.ExportBatchJob)

	// 护栏
	r.GET("/ragops/guard-policies", core.Perm("ragops:list"), h.ListGuardPolicies)
	r.POST("/ragops/guard-policies", core.Perm("ragops:edit"), audit("create"), h.CreateGuardPolicy)
	r.DELETE("/ragops/guard-policies", core.Perm("ragops:delete"), audit("delete"), h.DeleteGuardPoliciesBatch)
	r.PUT("/ragops/guard-policies/:id", core.Perm("ragops:edit"), audit("update"), h.UpdateGuardPolicy)
	r.DELETE("/ragops/guard-policies/:id", core.Perm("ragops:delete"), audit("delete"), h.DeleteGuardPolicy)
	r.POST("/ragops/guard/check", core.Perm("ragops:edit"), audit("check"), h.GuardCheck)

	// 主动推送订阅
	r.GET("/ragops/push-subscriptions", core.Perm("ragops:list"), h.ListPushSubscriptions)
	r.POST("/ragops/push-subscriptions", core.Perm("ragops:edit"), audit("create"), h.CreatePushSubscription)
	r.DELETE("/ragops/push-subscriptions", core.Perm("ragops:delete"), audit("delete"), h.DeletePushSubscriptionsBatch)
	r.PUT("/ragops/push-subscriptions/:id", core.Perm("ragops:edit"), audit("update"), h.UpdatePushSubscription)
	r.DELETE("/ragops/push-subscriptions/:id", core.Perm("ragops:delete"), audit("delete"), h.DeletePushSubscription)
	r.POST("/ragops/push-subscriptions/:id/test", core.Perm("ragops:edit"), audit("test"), h.TestPushSubscription)
	r.POST("/ragops/push/dispatch", core.Perm("ragops:edit"), audit("dispatch"), h.DispatchPush)

	// AutoRAG（自动调参 + 自动测试题）
	r.POST("/ragops/autorag/run", core.Perm("ragops:edit"), audit("autorag", "run"), h.RunAutoRag)
	r.POST("/ragops/autorag/questions", core.Perm("ragops:edit"), audit("autorag", "generate"), h.GenerateAutoRagQuestions)

	// 摄取自愈（失败重试 / 卡住续跑 / 到期同步）
	r.POST("/ragops/self-heal/run", core.Perm("ragops:edit"), audit("self-heal", "run"), h.RunSelfHeal)

	// 演示 / 样板数据（幂等种子）
	r.POST("/ragops/demo/seed", core.Perm("ragops:edit"), audit("seed"), h.SeedDemo)

	// 面板化运维：备份 / 恢复 / 重建索引 / 清缓存 / 运维状态
	r.GET("/ragops/maintenance/status", core.Perm("ragops:list"), h.MaintenanceStatus)
	r.GET("/ragops/maintenance/backups", core.Perm("ragops:list"), h.MaintenanceBackups)
	r.POST("/ragops/maintenance/cache/clear", core.Perm("ragops:edit"), audit("maintenance", "cache-clear"), h.MaintenanceCacheClear)
	r.POST("/ragops/maintenance/reindex", core.Perm("ragops:edit"), audit("maintenance", "reindex"), h.MaintenanceReindex)
	r.POST("/ragops/maintenance/reindex-jobs", core.Perm("ragops:edit"), audit("maintenance", "reindex"), h.MaintenanceReindexStart)
	r.GET("/ragops/maintenance/reindex-jobs/:id", core.Perm("ragops:list"), h.MaintenanceReindexJob)
	r.POST("/ragops/maintenance/backup", core.Perm("ragops:edit"), audit("maintenance", "backup"), h.MaintenanceBackup)
	r.POST("/ragops/maintenance/restore", core.Perm("ragops:edit"), audit("maintenance", "restore"), h.MaintenanceRestore)

	// 知识图谱（native GraphRAG：实体 / 关系建图与查看）
	r.POST("/ragops/graph/build", core.Perm("ragops:edit"), audit("graph", "build"), h.GraphBuild)
	r.GET("/ragops/graph/stats", core.Perm("ragops:list"), h.GraphStats)
	r.GET("/ragops/graph/entities", core.Perm("ragops:list"), h.GraphEntities)
	r.GET("/ragops/graph/relations", core.Perm("ragops:list"), h.GraphRelations)

	// 国密 / 加密自检
	r.GET("/ragops/crypto/status", core.Perm("ragops:list"), h.CryptoStatus)
	r.POST("/ragops/crypto/selftest", core.Perm("ragops:edit"), audit("crypto", "selftest"), h.CryptoSelfTest)

	// 可选定时触发：仅当 NEXRAG_SELFHEAL_INTERVAL_SEC > 0 时启动，随进程优雅退出。
	svc.startSelfHealTicker(d)
}
