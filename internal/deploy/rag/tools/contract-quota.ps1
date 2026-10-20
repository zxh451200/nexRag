# contract-quota.ps1 —— 对外 API「user 维度每日配额」端到端契约（真实后端 + 真实 MySQL + 本地 mockmodel）。
# 覆盖：存在 scope=user 配额时，POST /api/v1/v1/chat/completions 应「按调用方 user 计费」——
#   同一 user 第 1 次放行、第 2 次 429（quota_exceeded）；不同 user 互不影响。
# 前置：① nexadmin-server 在 -BaseUrl 运行；② mockmodel 在 -MockUrl 运行。
# 用法：pwsh -File internal/deploy/rag/tools/contract-quota.ps1 [-BaseUrl http://127.0.0.1:18080] [-MockUrl http://127.0.0.1:19090]
param(
  [string]$BaseUrl = "http://127.0.0.1:18080",
  [string]$MockUrl = "http://127.0.0.1:19090",
  [string]$User = "admin",
  [string]$Pass = "Admin@12345"
)
$ErrorActionPreference = "Stop"
$Api = $BaseUrl.TrimEnd("/") + "/api/v1"
$script:okN = 0; $script:badN = 0
function Ok($m) { $script:okN++; Write-Host ("  [PASS] " + $m) -ForegroundColor Green }
function Bad($m, $e) { $script:badN++; Write-Host ("  [FAIL] " + $m + " :: " + $e) -ForegroundColor Red }
function Req($method, $url, $body, $headers) {
  $p = @{ Method = $method; Uri = $url; SkipHttpErrorCheck = $true; TimeoutSec = 60 }
  if ($headers) { $p.Headers = $headers }
  if ($null -ne $body) { $p.Body = ($body | ConvertTo-Json -Depth 12 -Compress); $p.ContentType = "application/json" }
  $r = Invoke-WebRequest @p
  $j = $null; try { $j = $r.Content | ConvertFrom-Json } catch {}
  [pscustomobject]@{ Status = [int]$r.StatusCode; Raw = $r.Content; Json = $j }
}

Write-Host "[0] 连接" -ForegroundColor Cyan
$health = Req GET ($MockUrl.TrimEnd("/") + "/health") $null $null
if ($health.Status -ne 200) { throw "mockmodel 未就绪: " + $MockUrl }
Ok "mockmodel health"
$login = Req POST "$Api/auth/login" @{ type = "password"; username = $User; password = $Pass }
if ($login.Status -ne 200) { throw "登录失败: " + $login.Raw }
$H = @{ Authorization = "Bearer " + $login.Json.data.accessToken }
Ok "login"
  $ref = "cq-" + (Get-Date -Format "MMddHHmmss")   # 每轮唯一：user 维度计数落库、跨轮不清零，故用唯一 user_ref 保证首调必放行

$v1 = $MockUrl.TrimEnd("/") + "/v1"
$modelId = $null; $keyId = $null; $quotaId = $null
try {
  Write-Host "[1] 配置 chat(llm) 模型 -> mockmodel" -ForegroundColor Cyan
  $cm = Req POST "$Api/ragmodels" @{ kind = "llm"; name = "cq-chat"; provider = "openai"; baseUrl = $v1; model = "mock-chat"; enabled = $true; isDefault = $true } $H
  if ($cm.Status -ne 200) { Bad "create llm model" $cm.Raw } else { $modelId = $cm.Json.data.id; Ok "create llm model" }

  Write-Host "[2] 建 key + user 维度配额（dailyRequests=1）" -ForegroundColor Cyan
  $kc = Req POST "$Api/ragapis/keys" @{ name = "cq-key"; scopes = "chat"; enabled = $true; quotaDaily = 0 } $H
  if ($kc.Status -ne 200 -or -not $kc.Json.data.key) { throw "create key failed: " + $kc.Raw }
  $keyId = $kc.Json.data.id; $KH = @{ Authorization = "Bearer " + $kc.Json.data.key }
  $q = Req POST "$Api/ragapis/quotas" @{ scope = "user"; refId = $ref; dailyRequests = 1; dailyTokens = 0; enabled = $true } $H
  if ($q.Status -ne 200) { throw "create user quota failed: " + $q.Raw }
  $quotaId = $q.Json.data.id; Ok ("create user quota (refId=" + $ref + ", dailyRequests=1)")

  Write-Host "[3] 契约：同一 user 第 1 次放行、第 2 次 429；其它 user 不受影响" -ForegroundColor Cyan
  $body = @{ model = "mock-chat"; messages = @(@{ role = "user"; content = "你好" }); user = $ref }
  $c1 = Req POST "$Api/v1/chat/completions" $body $KH
  if ($c1.Status -eq 200) { Ok ("chat #1 (user=" + $ref + ") 200") } else { Bad "chat #1 期望 200" $c1.Raw }
  $c2 = Req POST "$Api/v1/chat/completions" $body $KH
  if ($c2.Status -eq 429) { Ok ("chat #2 (user=" + $ref + ") 429 quota_exceeded") } else { Bad "chat #2 期望 429" $c2.Raw }
  $body2 = @{ model = "mock-chat"; messages = @(@{ role = "user"; content = "你好" }); user = ($ref + "-other") }
  $c3 = Req POST "$Api/v1/chat/completions" $body2 $KH
  if ($c3.Status -eq 200) { Ok ("chat #3 (user=" + $ref + "-other) 200（未被同一 user 配额误伤）") } else { Bad "chat #3 期望 200" $c3.Raw }
}
finally {
  if ($quotaId) { Req DELETE "$Api/ragapis/quotas/$quotaId" $null $H | Out-Null }
  if ($keyId) { Req DELETE "$Api/ragapis/keys/$keyId" $null $H | Out-Null }
  if ($modelId) { Req DELETE "$Api/ragmodels/$modelId" $null $H | Out-Null }
  Write-Host "  [cleanup] 已删除 quota / key / model"
}

Write-Host ""
Write-Host ("== contract-quota: PASS=" + $script:okN + " FAIL=" + $script:badN + " ==")
if ($script:badN -gt 0) { exit 1 }