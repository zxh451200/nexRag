# nexRag 交付 → NexAdmin 框架团队：缺陷与改进反馈函（可直接提 Issue）

> 生成日期：2026-10-22　提交方：nexRag（NexAdmin 二开项目）
> 范围：开发全过程中发现的**框架级**问题（`core/` `modules/` `pkg/` `web/src/framework/` `migrations/framework/` 等框架区）。
> 立场：依据 `AGENTS.md` §2.5，框架区一律不手改；下列每一条在业务侧均已用替代方案落地或明确无法替代，替代详情见同目录 `交付与偏差说明.md`。
> 用法：每条即一个可提的 Issue，格式为「问题 / 证据 / 期望 / 影响 / 复现步骤 / 建议优先级」。

## 汇总

| 编号 | 标题 | 类型 | 建议优先级 | 业务侧是否有替代 |
|---|---|---|---|---|
| R1 | 缺 request-id 中间件与 `core.WithMiddleware` 注入口 | 缺失能力 | 高 | 有（模块级 trace，无法贯通框架审计 / SSE） |
| R2 | `core/job` 缺周期任务 / cron 注册入口 | 缺失能力 | 高 | 有（DB 原子抢占 + ticker，有触发抖动） |
| R3 | SPA 缺匿名 / 公开页面注册机制 | 缺失能力 | 中 | 有（Go handler 输出原生 HTML） |
| R4 | 迁移运行器不支持信创数据库（达梦 / KingbaseES / OceanBase） | 缺失能力 | 中 | 无（直接阻塞信创落地） |
| R5 | 框架无内置 Markdown 渲染组件 | 缺失能力 | 低 | 有（用户区自建 + 6 依赖） |
| R6 | 第三方 OIDC provider 缺运行时管理接口 + env 覆盖嵌套键失效 | 缺陷 | 中 | 有（仅能写 `config.yaml`） |
| R7 | 登录方式策略缺「仅 SSO / 禁用密码登录」开关 | 缺失能力 | 低-中 | 无（需改代码或反代拦截） |
| R8 | `modules/dashboard` 指标查询引用框架自身不存在的列 | 缺陷（框架内部不一致） | 中 | 已有（用户区绕过：替代模块 + 整页覆盖，见 §R8） |

---

## R1　缺 request-id 中间件与 `core.WithMiddleware` 注入口（优先级：高）

**问题**：框架没有 request-id 中间件，也没有把自定义中间件挂进默认链的注入口；业务无法生成 / 透传一个全链路 `X-Request-Id`。

**证据**：
- `core/middleware/` 只有 `auth.go` / `common.go` / `ratelimit.go`，无 request-id。
- `core.Option` 只有 `WithTenantResolver` / `WithDomainLookup` / `WithAuth`（`core/app.go:71,74,77`）与 `WithStatic`（`core/static.go:16`）。
- 全仓仅对象存储读对端 `X-Amz-Request-Id`（`core/storage/s3.go:54,193`），没有生成与贯穿。

**期望**：`core/middleware` 增加 `RequestID()`（读取或生成 `X-Request-Id`，注入 `context` 与响应头）并在默认中间件链启用；或提供 `core.WithMiddleware(...)` 注入口，允许二开挂载自定义中间件。

**影响**：请求无法跨「框架审计 / 业务日志 / SSE 流」统一追溯，排障只能到模块级；多实例下更难串联链路上游。

**复现步骤**：
1. 启动服务，请求任意接口。
2. 观察响应头：无 `X-Request-Id`。
3. 全仓搜索 request-id 相关实现：无（`grep -ri requestid core/ modules/` 无业务可用实现）。

**业务侧替代**：各 rag 模块内部自造 trace id 记日志（见 `交付与偏差说明.md` §25.3、§53.2）。

---

## R2　`core/job` 缺周期任务 / cron 注册入口（优先级：高）

**问题**：异步任务只有「一次性注册」，没有周期 / cron 注册，也无多实例「同窗口只触发一次」的保证。

**证据**：`core/job/job.go:122` 仅 `Register(typ string, h Handler)`（只有异步执行、无周期注册）。

**期望**：`job.RegisterCron(spec, typ, h)` 或 `job.Every(interval, typ, h)`；多实例下同窗口只触发一次（可复用框架 / Redis 分布式锁）。

**影响**：定时类需求只能业务侧自建「数据库原子抢占 + ticker」兜底，代价是最长一个轮询周期的触发抖动。

**复现步骤**：`grep -n "func Register" core/job/job.go` → 仅见 `Register`，无 cron / every 之类接口。

**业务侧替代**：`ragorch` 定时触发器以 DB 原子抢占 + ticker 兜底（迁移 `032` 的 `next_fire_at`），跨实例已保证只触发一次（见 `交付与偏差说明.md` §58）。

---

## R3　SPA 缺匿名 / 公开页面注册机制（优先级：中）

**问题**：SPA 页面统一被 `RequireAuth` 包裹，没有「公开且不进布局」的页面注册方式。

**证据**：`web/src/framework/router/AppRoutes.tsx:62,71`、`web/src/framework/auth/RequireAuth.tsx:6` —— 所有业务页面都进 `RequireAuth` + `AppLayout`。

**期望**：框架支持在 `route.tsx` 声明 `public: true`（渲染时跳过 `RequireAuth` 与 `AppLayout`），或在 `core` 提供匿名静态页挂载点。

**影响**：公开分享页 / 嵌入式页面无法用 React 组件与 i18n 实现，只能在 Go 侧输出原生 HTML/JS，样式须再维护一套。

**复现步骤**：在 `web/src/pages/` 下声明一个 `route.tsx`，尝试给某条路由加 `public: true` → 无该字段，页面仍强制登录。

**业务侧替代**：`ragapp` 的分享页 / iframe 挂件由 Go handler 直接输出原生 HTML/JS，调用 `d.Public` 匿名 API（分享 token + 限流，见 `交付与偏差说明.md` 发布 / 嵌入章节）。

---

## R4　迁移运行器不支持信创数据库（优先级：中）

**问题**：迁移运行器只认 mysql / mariadb / postgres 三套，没有达梦 / KingbaseES / OceanBase 方言。

**证据**：`migrations/{framework,business}` 仅 `mysql` / `mariadb` / `postgres` 三套；`core/migrate` 无 `dm` / `kingbase` / `oceanbase` 分支。

**期望**：迁移运行器支持 `dm` / `kingbase` / `oceanbase`（或提供「自定义 dialect + 迁移目录映射」的扩展点）。

**影响**：**直接阻塞信创数据库落地** —— 业务迁移已按三引擎各写好一份，但目标库不在列，无法在信创库上初始化。

**复现步骤**：`ls migrations/business` → 仅三目录；配置 `database.type` 为信创库 → 迁移器不认识。

**业务侧替代**：**无**。当前仅对信创 OS 做交叉编译实证（见 `交付与偏差说明.md` 信创 / 合规章节）。

---

## R5　框架无内置 Markdown 渲染组件（优先级：低）

**问题**：框架未提供 Markdown 渲染组件，二开项目需各自引入并维护依赖。

**证据**：`web/src/framework` 无 Markdown 组件；业务侧自建 `web/src/pages/ragchat/Markdown.tsx` 并自行新增 6 个依赖。

**期望**：框架内置一个安全默认的 `Markdown`（GFM、代码高亮、可选数学），供各业务模块复用。

**影响**：每个二开项目重复引依赖、重复做 XSS 消毒与样式统一。

**复现步骤**：`grep -ril markdown web/src/framework` → 无结果。

**业务侧替代**：用户区自建组件 + 依赖（见 `交付与偏差说明.md` §61）。

---

## R6　第三方 OIDC provider 缺运行时管理接口 + env 覆盖嵌套键失效（优先级：中）

**问题**：OIDC 客户端 provider 只能静态配置，后台设置页与运行时 provider 不联动；且 env 覆盖嵌套 provider 键在 viper 语义下不生效。

**证据**：
- provider 只有静态来源 `core/config.ProviderConf`（读 `cfg.Auth.Providers`，即 `config.yaml` / `default.yaml` / env）；全仓唯一写 `Auth.Providers` 的是测试文件。
- 后台「系统设置」的 `auth` 分区只落 `sys_setting`；读 `sys_setting` 的只有 `ai`（`core/ai.FromSettings`）与 `security`（`modules/system/user/auth.go`），没有代码读 `auth` 分区构造运行时 provider。
- 实测：设置页显示 `auth.providers.oidc.enabled=false`，而 `/auth/providers` 仍按 `config.yaml` 生效 —— 设置页与运行时 provider 不联动。
- `default.yaml` 里 `auth.providers: {}` 无子键，`AutomaticEnv` 只对已知键生效 → env 覆盖嵌套 provider 键不生效。

**期望**：提供运行时可新增 / 修改 / 启停 OIDC provider 的管理接口（落库 + 热生效），后台设置页 `auth` 分区与其联动；或至少修正 `auth.providers.*` 的 env 覆盖语义为可覆盖嵌套键。

**影响**：多环境下发 provider 只能改配置文件，管理侧无法自助；企业统一身份接入运维不便。

**复现步骤**：
1. 后台「系统设置」把 OIDC enabled 置 false 并保存。
2. `GET /api/v1/auth/providers` → 仍返回按 `config.yaml` 生效的 provider。
3. 用 `NEXADMIN_AUTH_PROVIDERS_OIDC_ENABLED=true` 覆盖 → 不生效。

**业务侧替代**：provider 只能写在用户区 `config/config.yaml`（本机测试指向 `internal/deploy/rag/tools/testidp` 最小 IdP，见 `交付与偏差说明.md` §64）。

---

## R7　登录方式策略缺「仅 SSO / 禁用密码登录」开关（优先级：低-中）

**问题**：企业要做「只允许 SSO、禁用密码登录」时，框架没有可配置开关，密码登录入口不读登录方式策略。

**证据**：
- `auth.methods`（`cfg.Auth.Methods`）只被 `/auth/methods`、个人中心绑定列表、手机号登录开关读取用于**展示**。
- `POST /auth/login` 密码路径不读 `Auth.Methods`（`modules/system/user/auth.go` 的 `passwordLogin` 只校验 `req.Type == "password"`）。
- 后台「安全设置」（`sys_setting.security`）只读 `maxAttempts` / `lockMinutes`。

**期望**：提供「禁用密码登录 / 仅 SSO」的策略开关（配置或设置分区），并在密码登录入口统一强制校验。

**影响**：无法纯配置实现 SSO-only；只能改代码或在反向代理层拦 `POST /api/v1/auth/login`。

**复现步骤**：关闭密码登录期望项后仍可 `POST /api/v1/auth/login`（type=password）成功登录。

**业务侧替代**：无（provider 侧只能启用第三方登录，关不掉密码登录）；临时可在网关 / 反向代理拦截（见 `交付与偏差说明.md` §46.3）。

---

## R8　`modules/dashboard` 指标查询引用框架自身不存在的列（优先级：中）

**问题**：dashboard 的查询列名与框架自身迁移 schema 对不上，导致三个指标每次静默失败。

**证据**：
- `modules/dashboard/module.go:139,173` 查 `SELECT COUNT(*) FROM sys_message WHERE ... is_read = ?`；`:160` 查 `SELECT oper_type AS type ... FROM sys_oper_log`。
- 框架迁移实际建的是 `sys_message.read_at`（无 `is_read`）与 `sys_oper_log.type`（无 `oper_type`）。
- 实测（真实 MySQL）：`GET /api/v1/dashboard/stats` 返回 200，但 `message.unread` / `todos` / `oper.types` 三个指标每次以 DEBUG 级静默失败（`Error 1054 (42S22): Unknown column is_read`），首页对应卡片恒为 0。

**期望**：把 dashboard 的查询与框架自己的迁移 schema 对齐（用 `read_at` / `type`，或改迁移补列）。

**影响**：首页「未读消息 / 待办 / 操作类型」三张卡片恒为 0，属框架内部不一致（列名对不上），非环境问题。

**复现步骤**：
1. 启动服务，`GET /api/v1/dashboard/stats` → 200。
2. 看服务端日志 → 每次出现 `Unknown column is_read` / `oper_type`（DEBUG 级）。
3. 核对迁移：`sys_message` 有 `read_at` 无 `is_read`；`sys_oper_log` 有 `type` 无 `oper_type`。

**业务侧替代**：**已落地用户区绕过**（不改框架区）：`internal/modules/ragdashboard` 提供**不同 Name** 的替代模块，注册 `GET /dashboard/ragstats`（用正确列名 `read_at` / `type` 重算；路径避开与内置模块同 method+path 冲突，故**不依赖 `disabled_modules`**）；前端 `web/src/pages/ragdashboard` 以相同 path 整页覆盖内置页。实测三指标从恒 0 变为真实值（未读 2 / 待办 2 / 操作类型 5 类）。仍建议框架侧修正内置模块，届时本绕过成为冗余。详见 `交付与偏差说明.md` §68。

---

## 附：非框架缺口（业务侧设计取舍，无需动框架）

- `biz_rag_document` 不持久化正文 → 非数据源文档的「重建索引」只能等待引擎侧重解析，彻底自愈需内容留存或引擎侧重解析入口。
- `biz_rag_sync_source` 无 per-source 同步间隔列 → 用统一默认 24h + `NEXRAG_SELFHEAL_SYNC_INTERVAL_SEC` 覆盖。

## 结语

以上 8 条均为框架级问题；除 R4 / R7 外，业务侧均已有可用替代实现（R8 已用用户区替代模块落地，见 §R8），交付不受阻。R4（信创库）与 R7（仅 SSO）建议尽快支持以匹配企业 / 信创场景；R8 属框架内部不一致，仍建议优先修正。相关实测与替代细节见同目录 `交付与偏差说明.md`。
