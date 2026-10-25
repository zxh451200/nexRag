// Package ragdashboard 是工作台聚合接口 GET /dashboard/ragstats 的用户区实现，无表。
//
// 为什么在用户区重写：框架内置 modules/dashboard 的原生 SQL 与框架自身迁移的列名不一致
// —— sys_message 的未读列是 read_at（不是 is_read）、sys_oper_log 的类型列是 type（不是 oper_type）
// —— 于是「未读消息 / 待办事项 / 操作类型占比」三项恒为 0（错误只落在 DEBUG 级日志里）。
// 框架区禁改，故按 AGENTS.md §2.4「替代模块 + 前端整页覆盖」的合法路径落地：本模块用正确列名重算，
// 前端 web/src/pages/ragdashboard 声明与内置页相同的 path 做整页覆盖（pages > 框架）。
//
// 路由用 /dashboard/ragstats 而非 /dashboard/stats：避免与仍在注册的内置模块同 method+path
// 重复注册（Gin 会 panic），这样无论内置模块是否被停用，服务都能正常启动。
//
// 各指标从其他模块的表只读统计；原生 SQL 不经租户 scope，每条都显式带 tenant_id；
// 某模块被停用（表不存在）或列缺失时对应指标退化为 0 / 空列表，不会让整个接口 500。
package ragdashboard

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"nextrag--git/core"

	"nextrag--git/core/auth"
	"nextrag--git/core/response"
	"nextrag--git/core/tenant"
	"nextrag--git/internal/ragtrace"
	"nextrag--git/pkg/apistat"
	"nextrag--git/pkg/idgen"
)

func init() { core.RegisterBuiltin(module{}) }

const trendDays = 7

// 登录日志“成功”的判定，与框架内置 dashboard 保持一致（依赖 sys_login_log.status 取值约定）。
const (
	loginOK   = "status = 'success'"
	loginFail = "status <> 'success'"
)

type module struct{}

func (module) Name() string { return "ragdashboard" }

// 工作台只要求登录（与内置 dashboard 一致，页面本身不挂权限点），各区块的数据在下面按需降级。
func (module) Register(r *gin.RouterGroup, d *core.Deps) {
	ragtrace.Install(r)
	ragtrace.InstallPublic(d.Public)
	apistat.Install(r, d.Public)
	loc := time.UTC
	if l, err := time.LoadLocation(d.Config.App.Timezone); err == nil && d.Config.App.Timezone != "" {
		loc = l
	}
	s := &service{db: d.DB, log: d.Log, loc: loc, dataDir: d.Config.DataDir}
	r.GET("/dashboard/ragstats", func(c *gin.Context) {
		response.OK(c, s.stats(c))
	})
}

// ---- 响应结构，与前端 web/src/pages/ragdashboard/api.ts 的 DashboardStats 一致 ----

type StatValue struct {
	Value int64   `json:"value"`
	Delta float64 `json:"delta"`
}

type Storage struct {
	UsedGB  float64 `json:"usedGb"`
	TotalGB float64 `json:"totalGb"`
	Percent float64 `json:"percent"`
	Delta   float64 `json:"delta"`
}

type LoginPoint struct {
	Date     string `json:"date"`
	Logins   int64  `json:"logins"`
	Failures int64  `json:"failures"`
}

type RequestPoint struct {
	Date     string `json:"date"`
	Requests int64  `json:"requests"`
	Errors   int64  `json:"errors"`
}

type OperType struct {
	Type  string `json:"type"`
	Value int64  `json:"value"`
}

type Todo struct {
	ID    string    `json:"id"`
	Kind  string    `json:"kind"` // message | notice
	Title string    `json:"title"`
	Time  time.Time `json:"time"`
}

type Notice struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Type      string    `json:"type"`
	Level     string    `json:"level"`
	PublishAt time.Time `json:"publishAt"`
}

type Stats struct {
	Users          StatValue      `json:"users"`
	TodayLogin     StatValue      `json:"todayLogin"`
	UnreadMessages StatValue      `json:"unreadMessages"`
	Storage        Storage        `json:"storage"`
	LoginTrend     []LoginPoint   `json:"loginTrend"`
	RequestTrend   []RequestPoint `json:"requestTrend"`
	OperTypes      []OperType     `json:"operTypes"`
	Todos          []Todo         `json:"todos"`
	RecentNotices  []Notice       `json:"recentNotices"`
}

type service struct {
	db      *gorm.DB
	log     *zap.Logger
	loc     *time.Location
	dataDir string
}

func (s *service) stats(c *gin.Context) Stats {
	ctx := c.Request.Context()
	tid, _ := tenant.From(ctx)
	var uid idgen.ID
	if cl := auth.ClaimsFrom(c); cl != nil {
		uid = cl.UserID
	}
	now := time.Now().In(s.loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, s.loc)

	out := Stats{LoginTrend: []LoginPoint{}, RequestTrend: []RequestPoint{}, OperTypes: []OperType{}, Todos: []Todo{}, RecentNotices: []Notice{}}

	// 用户总数及近 7 天增长率
	total := s.count(ctx, "users", "SELECT COUNT(*) FROM sys_user WHERE tenant_id = ?", tid)
	added := s.count(ctx, "users.added", "SELECT COUNT(*) FROM sys_user WHERE tenant_id = ? AND created_at >= ?", tid, today.AddDate(0, 0, -7).UTC())
	out.Users = StatValue{Value: total, Delta: pct(total, total-added)}

	// 今日登录与较昨日变化
	todayN := s.count(ctx, "login.today", "SELECT COUNT(*) FROM sys_login_log WHERE tenant_id = ? AND "+loginOK+" AND created_at >= ?", tid, today.UTC())
	yesterdayN := s.count(ctx, "login.yesterday", "SELECT COUNT(*) FROM sys_login_log WHERE tenant_id = ? AND "+loginOK+" AND created_at >= ? AND created_at < ?",
		tid, today.AddDate(0, 0, -1).UTC(), today.UTC())
	out.TodayLogin = StatValue{Value: todayN, Delta: pct(todayN, yesterdayN)}

	// 未读消息：sys_message 的未读判定是 read_at IS NULL（框架内置模块误用了 is_read）
	out.UnreadMessages = StatValue{Value: s.count(ctx, "message.unread", "SELECT COUNT(*) FROM sys_message WHERE tenant_id = ? AND user_id = ? AND read_at IS NULL", tid, uid)}
	out.Storage = s.storage(ctx, today)

	// 近 7 天登录趋势
	for i := trendDays - 1; i >= 0; i-- {
		from := today.AddDate(0, 0, -i)
		to := from.AddDate(0, 0, 1)
		q := "SELECT COUNT(*) FROM sys_login_log WHERE tenant_id = ? AND created_at >= ? AND created_at < ? AND "
		out.LoginTrend = append(out.LoginTrend, LoginPoint{
			Date:     from.Format("01-02"),
			Logins:   s.count(ctx, "login.trend.ok", q+loginOK, tid, from.UTC(), to.UTC()),
			Failures: s.count(ctx, "login.trend.fail", q+loginFail, tid, from.UTC(), to.UTC()),
		})
	}
	// 请求趋势来自进程内统计（apistat），重启后清零
	for _, d := range apistat.Default.Days(trendDays) {
		out.RequestTrend = append(out.RequestTrend, RequestPoint{Date: d.Date.In(s.loc).Format("01-02"), Requests: d.Requests, Errors: d.Errors})
	}

	// 操作类型占比：sys_oper_log 的类型列是 type（框架内置模块误用了 oper_type）
	var ops []OperType
	s.try("oper.types", func() error {
		return s.db.WithContext(ctx).Raw("SELECT type, COUNT(*) AS value FROM sys_oper_log WHERE tenant_id = ? AND created_at >= ? GROUP BY type ORDER BY value DESC LIMIT 5",
			tid, today.AddDate(0, 0, -(trendDays-1)).UTC()).Scan(&ops).Error
	})
	if ops != nil {
		out.OperTypes = ops
	}

	// 待办：未读消息（read_at IS NULL）
	var msgs []struct {
		ID        idgen.ID
		Title     string
		CreatedAt time.Time
	}
	s.try("todos", func() error {
		return s.db.WithContext(ctx).Raw("SELECT id, title, created_at FROM sys_message WHERE tenant_id = ? AND user_id = ? AND read_at IS NULL ORDER BY created_at DESC LIMIT 5",
			tid, uid).Scan(&msgs).Error
	})
	for _, m := range msgs {
		out.Todos = append(out.Todos, Todo{ID: m.ID.String(), Kind: "message", Title: m.Title, Time: m.CreatedAt.UTC()})
	}

	var notices []struct {
		ID        idgen.ID
		Title     string
		Type      string
		Level     string
		PublishAt time.Time
	}
	s.try("notices", func() error {
		return s.db.WithContext(ctx).Raw("SELECT id, title, type, level, publish_at FROM sys_notice WHERE tenant_id = ? AND publish_at IS NOT NULL AND publish_at <= ? ORDER BY publish_at DESC LIMIT 4",
			tid, time.Now().UTC()).Scan(&notices).Error
	})
	for _, n := range notices {
		out.RecentNotices = append(out.RecentNotices, Notice{ID: n.ID.String(), Title: n.Title, Type: n.Type, Level: n.Level, PublishAt: n.PublishAt.UTC()})
	}
	return out
}

// storage 用 sys_file 累计已用空间，总量取数据目录所在磁盘（非 unix 平台取不到，返回 0）。
func (s *service) storage(ctx context.Context, today time.Time) Storage {
	tid, _ := tenant.From(ctx)
	used := s.count(ctx, "storage.used", "SELECT COALESCE(SUM(size), 0) FROM sys_file WHERE tenant_id = ?", tid)
	week := s.count(ctx, "storage.week", "SELECT COALESCE(SUM(size), 0) FROM sys_file WHERE tenant_id = ? AND created_at >= ?", tid, today.AddDate(0, 0, -7).UTC())
	const gb = 1024 * 1024 * 1024
	st := Storage{UsedGB: round1(float64(used) / gb), TotalGB: round1(float64(diskTotal(s.dataDir)) / gb), Delta: pct(used, used-week)}
	if st.TotalGB > 0 {
		st.Percent = round1(float64(used) / gb / st.TotalGB * 100)
	}
	return st
}

// count 执行 COUNT/SUM 查询，失败（表不存在、列缺失等）返回 0 并记一条 debug 日志。
func (s *service) count(ctx context.Context, what, sql string, args ...any) int64 {
	var n int64
	s.try(what, func() error { return s.db.WithContext(ctx).Raw(sql, args...).Scan(&n).Error })
	return n
}

func (s *service) try(what string, f func() error) {
	if err := f(); err != nil {
		s.log.Debug("ragdashboard: metric unavailable", zap.String("metric", what), zap.Error(err))
	}
}

func round1(v float64) float64 { return float64(int64(v*10+0.5)) / 10 }

// pct 返回 cur 相对 prev 的变化百分比；prev 为 0 时无法比较，返回 0。
func pct(cur, prev int64) float64 {
	if prev <= 0 {
		return 0
	}
	return round1(float64(cur-prev) / float64(prev) * 100)
}
