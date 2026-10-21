# ragapi —— OpenAI 兼容对外 API

## Base URL

对外接口挂在模块路由的 /v1 前缀下，而模块路由又挂在框架的 /api/v1 下，所以**最终前缀是 /api/v1/v1**：

- GET `/api/v1/v1/models`
- POST `/api/v1/v1/chat/completions`
- POST `/api/v1/v1/embeddings`
- POST `/api/v1/v1/rerank`

把 OpenAI SDK 的 `base_url` 设为 `https://<host>/api/v1/v1`，`api_key` 设为控制面创建的 key（形如 `sk-...`）即可。

## 鉴权

请求头 `Authorization: Bearer <key>`。服务端只存 `sha256(key)` 与 8 位前缀，明文仅在创建时返回一次。
校验项：key 存在、`enabled`、未过期、scope 命中（`chat` / `embeddings` / `rerank`）、未超每日配额。

## 端点

### models
```bash
curl https://<host>/api/v1/v1/models -H "Authorization: Bearer sk-xxxxxxxx"
```
返回 `{"object":"list","data":[{"id":"<模型名>","object":"model","created":<unix秒>,"owned_by":"nexrag"}]}`。

模型来源：`biz_rag_model` 中 `enabled=true` 且 `kind ∈ {llm,embedding,rerank}` 记录的 `model` 字段（为空取 `name`）；
一个都没配时回落到内置默认名（`bge-m3` / `bge-reranker-v2-m3`，可用 `NEXRAG_LLM_MODEL` / `NEXRAG_EMBEDDING_MODEL` / `NEXRAG_RERANK_MODEL` 覆盖），**始终至少返回 1 条**，不会 500。

### chat/completions
```bash
curl https://<host>/api/v1/v1/chat/completions \
  -H "Authorization: Bearer sk-xxxxxxxx" -H "Content-Type: application/json" \
  -d '{"model":"","messages":[{"role":"user","content":"你好"}],"stream":false}'
```
- 非流式：`{id,object:"chat.completion",model,choices:[{message:{role:"assistant",content},finish_reason}],usage:{prompt_tokens,completion_tokens,total_tokens}}`
- 流式（`"stream":true`）：SSE，每段 `data: {"choices":[{"delta":{"content":"..."}}]}`，结束 `data: [DONE]`。
- `"stream_options":{"include_usage":true}` 时，在 `data: [DONE]` 之前补一个 `choices` 为空数组、带 `usage:{prompt_tokens,completion_tokens,total_tokens}` 的 chunk（OpenAI 语义）；缺省或 `false` 时行为不变。
- 内部用 `internal/ragpipeline`：Question 取最后一条 user message，KB 取 key 上配置的 `kb_ids`。

### embeddings
```bash
curl https://<host>/api/v1/v1/embeddings \
  -H "Authorization: Bearer sk-xxxxxxxx" -H "Content-Type: application/json" \
  -d '{"model":"","input":["a","b"]}'
```
返回 `{object:"list",data:[{object:"embedding",index,embedding}],model,usage}`。

### rerank
```bash
curl https://<host>/api/v1/v1/rerank \
  -H "Authorization: Bearer sk-xxxxxxxx" -H "Content-Type: application/json" \
  -d '{"model":"","query":"q","documents":["d1","d2"],"top_n":2}'
```
返回 `{model,results:[{index,relevance_score}]}`。

## 配额口径

`biz_rag_quota` 按维度设置每日上限（`daily_requests` / `daily_tokens`，0 = 不限）：

- `key`：按该 API Key 当日计数（落在 `biz_rag_api_key.used_*`，跨天自动重置）。
- `tenant`：按租户当日用量汇总（读 `biz_rag_usage_daily`）。
- `user`：按请求体 `user` 字段标识的 user 当日计数（落在 `biz_rag_user_usage`）。
  `ref_id` 非空时只卡该 user；请求未带 `user` 视为不参与 user 维度。

三个维度独立累加，任一超限即返回 429 `quota_exceeded`；读用量失败时放行（fail-open）。

## 错误

OpenAI 风格 `{"error":{"message","type","param","code"}}`（`param` 恒为 `null`），HTTP 状态与 `type` 对齐：

- 401 `authentication_error`：key 缺失 / 无效 / 停用 / 过期（code `invalid_api_key`）
- 403 `authentication_error`：scope 不足（code `insufficient_scope`）
- 400 `invalid_request_error`：请求非法（code `bad_request`）
- 404 `invalid_request_error`：模型未配置 / 未知（code `model_not_found`）
- 429 `rate_limit_error`：超每日配额（code `quota_exceeded`）
- 500 `server_error`：上游异常（code `upstream_error`）

## 控制面（需登录，权限 ragapi:list/edit/delete）

- `GET/POST /api/v1/ragapis/keys`、`GET/PUT/DELETE /api/v1/ragapis/keys/:id`（POST 响应里一次性返回明文 key）
- `GET /api/v1/ragapis/usage?start=&end=`（按天聚合，读 `internal/ragusage`）
- `GET/POST /api/v1/ragapis/quotas`、`GET/PUT/DELETE /api/v1/ragapis/quotas/:id`

## 租户处理说明

对外端点位于 `d.Public`，匿名请求经框架 Tenant 中间件后拿到的是默认租户，没有真实租户上下文。
因此鉴权时先用 `tenant.Skip`（配合 `key_hash` 全局唯一索引）跨租户命中 `biz_rag_api_key`，
再 `tenant.With(ctx, key.TenantID)` 切到该 key 的归属租户，后续用 `ragpipeline` / `ragusage` 都基于这个租户上下文。
