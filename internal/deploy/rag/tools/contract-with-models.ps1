# contract-with-models.ps1 —— 用本地 mockmodel（OpenAI 兼容）补齐「需外部模型」的两项契约：
#   POST /v1/embeddings、POST /v1/rerank 在控制面配置了 embedding / rerank 模型后应返回 200 且结构正确。
# 本脚本会临时创建 embedding / rerank 模型记录与一个 key，跑完自动删除记录与 key（不留数据）。
#
# 前置：① nexadmin-server 已在 -BaseUrl 运行；② mockmodel 已在 -MockUrl 运行：
#   go run ./internal/deploy/rag/tools/mockmodel -addr 127.0.0.1:19090 -dim 64
# 用法：pwsh -File internal/deploy/rag/tools/contract-with-models.ps1 [-Full]
#   -Full 会在两项契约后、清理前追加跑一遍完整 contract-smoke.ps1（此时模型已配好，应 0 FAIL）。
param(
  [string]$BaseUrl = "http://127.0.0.1:18080",
  [string]$MockUrl = "http://127.0.0.1:19090",
  [string]$User = "admin",
  [string]$Pass = "Admin@12345",
  [switch]$Full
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

$v1 = $MockUrl.TrimEnd("/") + "/v1"
$createdModels = @()
$keyId = $null
try {
  Write-Host "[1] 配置 embedding / rerank 模型（指向 mockmodel）" -ForegroundColor Cyan
  $em = Req POST "$Api/ragmodels" @{ kind = "embedding"; name = "cs-embed"; provider = "openai"; baseUrl = $v1; model = "mock-embed"; dimension = 64; enabled = $true; isDefault = $true } $H
  if ($em.Status -ne 200) { Bad "create embedding model" $em.Raw } else { $createdModels += $em.Json.data.id; Ok "create embedding model" }
  $rm = Req POST "$Api/ragmodels" @{ kind = "rerank"; name = "cs-rerank"; provider = "openai"; baseUrl = $v1; model = "mock-rerank"; enabled = $true; isDefault = $true } $H
  if ($rm.Status -ne 200) { Bad "create rerank model" $rm.Raw } else { $createdModels += $rm.Json.data.id; Ok "create rerank model" }

  $kc = Req POST "$Api/ragapis/keys" @{ name = "cs-models"; scopes = "embeddings,rerank"; enabled = $true; quotaDaily = 0 } $H
  if ($kc.Status -ne 200 -or -not $kc.Json.data.key) { throw "create key failed: " + $kc.Raw }
  $keyId = $kc.Json.data.id; $KH = @{ Authorization = "Bearer " + $kc.Json.data.key }

  Write-Host "[2] 对外契约：embeddings / rerank" -ForegroundColor Cyan
  $emb = Req POST "$Api/v1/embeddings" @{ model = "mock-embed"; input = @("hello world", "报销制度与流程") } $KH
  if ($emb.Status -eq 200 -and $emb.Json.data.Count -ge 2 -and $emb.Json.data[0].embedding.Count -eq 64) {
    Ok ("embeddings 200：n=" + $emb.Json.data.Count + " dim=" + $emb.Json.data[0].embedding.Count + " usage.total=" + $emb.Json.usage.total_tokens)
  } else { Bad "embeddings 契约" $emb.Raw }

  $rr = Req POST "$Api/v1/rerank" @{ model = "mock-rerank"; query = "报销流程"; documents = @("报销制度与流程", "与主题无关的内容", "发票与差旅"); topN = 2 } $KH
  if ($rr.Status -eq 200 -and $rr.Json.results.Count -ge 1 -and $null -ne $rr.Json.results[0].relevance_score) {
    Ok ("rerank 200：n=" + $rr.Json.results.Count + " first.index=" + $rr.Json.results[0].index)
  } else { Bad "rerank 契约" $rr.Raw }

  Write-Host "[3] 模型连通性自检" -ForegroundColor Cyan
  $t1 = Req POST "$Api/ragmodels/$($em.Json.data.id)/test" $null $H
  if ($t1.Status -eq 200 -and $t1.Json.data.ok) { Ok ("model test(embedding) ok, " + $t1.Json.data.latencyMs + "ms") } else { Bad "model test(embedding)" $t1.Raw }
  $t2 = Req POST "$Api/ragmodels/$($rm.Json.data.id)/test" $null $H
  if ($t2.Status -eq 200 -and $t2.Json.data.ok) { Ok ("model test(rerank) ok, " + $t2.Json.data.latencyMs + "ms") } else { Bad "model test(rerank)" $t2.Raw }

  if ($Full) {
    Write-Host "`n[full] 复用 contract-smoke.ps1（模型已配好）" -ForegroundColor Cyan
    & pwsh -File (Join-Path $PSScriptRoot "contract-smoke.ps1") -BaseUrl $BaseUrl
    if ($LASTEXITCODE -eq 0) { Ok "[full] contract-smoke.ps1 通过" } else { Bad "[full] contract-smoke.ps1 失败" ("exit=" + $LASTEXITCODE) }
    & pwsh -File (Join-Path $PSScriptRoot "contract-voice.ps1") -BaseUrl $BaseUrl -MockUrl $MockUrl
    if ($LASTEXITCODE -eq 0) { Ok "[full] contract-voice.ps1 通过" } else { Bad "[full] contract-voice.ps1 失败" ("exit=" + $LASTEXITCODE) }
  }
}
finally {
  if ($keyId) { Req DELETE "$Api/ragapis/keys/$keyId" $null $H | Out-Null }
  foreach ($mid in $createdModels) { Req DELETE "$Api/ragmodels/$mid" $null $H | Out-Null }
  $kc2 = 0; if ($keyId) { $kc2 = 1 }
  Write-Host ("  [cleanup] 已删除模型记录 " + $createdModels.Count + " 个、key " + $kc2 + " 个")
}

Write-Host ("`n== contract-with-models: PASS=" + $script:okN + " FAIL=" + $script:badN + " ==")
if ($script:badN -gt 0) { exit 1 }