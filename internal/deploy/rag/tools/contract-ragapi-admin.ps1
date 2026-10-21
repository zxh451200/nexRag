# contract-ragapi-admin.ps1 —— ragapi「控制面」端到端契约（真实后端 + 真实 MySQL）。
# 覆盖：
#   ① 登录 POST /auth/login -> Bearer accessToken；
#   ② API Key 生命周期：POST /ragapis/keys 一次性明文 sk-；GET 可读；PUT enabled=false 回显；停用后
#      POST /api/v1/v1/chat/completions 被拒（401 invalid_api_key，鉴权先于模型解析，不需真模型）；
#   ③ 轮换：新建 key B，明文与 A 不同且都 sk-；DELETE A 后 GET A 404；
#   ④ 配额 CRUD：POST/GET 列表/GET 详情/PUT 回显 2/DELETE 后 404（refId 每轮唯一，避免跨轮残留）；
#   ⑤ 负例：非法 scope -> 400；⑥ 用量 GET /ragapis/usage 200 且 rows/sum 可读；
#   ⑦ 匿名 GET /ragapis/keys 401；⑧ finally 清理并复查 0 残留。
# 说明：**只覆盖控制面**；对外 /v1 推理链路已由 contract-with-models.ps1 / contract-quota.ps1 覆盖。
# 前置：nexadmin-server 在 -BaseUrl（本机 18086 起）；本机 MySQL 已在 config/config.yaml 配好。
# 用法：$env:NEXADMIN_SERVER_PORT='18086'; <起服务>; pwsh -File internal/deploy/rag/tools/contract-ragapi-admin.ps1 -BaseUrl http://127.0.0.1:18086
param(
  [string]$BaseUrl = "http://127.0.0.1:18080",
  [string]$User    = "admin",
  [string]$Pass    = "Admin@12345"
)
$ErrorActionPreference = "Stop"
$Api = $BaseUrl.TrimEnd("/") + "/api/v1"
$script:okN = 0; $script:badN = 0
function Ok($m){ $script:okN++; Write-Host ("  [PASS] " + $m) -ForegroundColor Green }
function Bad($m, $e){ $script:badN++; Write-Host ("  [FAIL] " + $m + " :: " + $e) -ForegroundColor Red }
function Note($m){ Write-Host ("  [note] " + $m) -ForegroundColor DarkGray }

# 200 路径：Invoke-RestMethod（遇 4xx 会抛异常，故仅用于期望成功的调用）。
function Get-Json($u){ Invoke-RestMethod -Uri ($Api + $u) -Method Get -Headers $H }
function Post-Json($u, $obj){
  $b = if ($null -eq $obj) { "{}" } else { $obj | ConvertTo-Json -Depth 12 -Compress }
  Invoke-RestMethod -Uri ($Api + $u) -Method Post -Headers $H -Body $b -ContentType "application/json"
}
function Put-Json($u, $obj){
  $b = if ($null -eq $obj) { "{}" } else { $obj | ConvertTo-Json -Depth 12 -Compress }
  Invoke-RestMethod -Uri ($Api + $u) -Method Put -Headers $H -Body $b -ContentType "application/json"
}
# 需断言状态码（含 4xx）的调用：Invoke-WebRequest -SkipHttpErrorCheck（照抄 contract-batch.ps1 的 Post-Raw 写法）。
function Get-Raw($u){ Invoke-WebRequest -Uri ($Api + $u) -Method Get -Headers $H -SkipHttpErrorCheck -TimeoutSec 60 }
function Get-RawNoAuth($u){ Invoke-WebRequest -Uri ($Api + $u) -Method Get -SkipHttpErrorCheck -TimeoutSec 60 }
function Del-Raw($u){ Invoke-WebRequest -Uri ($Api + $u) -Method Delete -Headers $H -SkipHttpErrorCheck -TimeoutSec 60 }
function Post-Raw($u, $obj, $headers){
  $b = if ($null -eq $obj) { "{}" } else { $obj | ConvertTo-Json -Depth 12 -Compress }
  $p = @{ Uri = ($Api + $u); Method = "Post"; Body = $b; ContentType = "application/json"; SkipHttpErrorCheck = $true; TimeoutSec = 60 }
  if ($headers) { $p.Headers = $headers }
  Invoke-WebRequest @p
}
function StatusOf($resp){ if ($null -eq $resp) { 0 } else { [int]$resp.StatusCode } }
function AsInt64($v){ if ($null -eq $v) { -1 } else { [int64]$v } }

$stamp = Get-Date -Format "MMddHHmmss"
$ref = "ragapiadmin-" + $stamp                 # 每轮唯一：quota 列表按 ref_id 复查残留
$keyName = "cqa-" + $stamp
$H = $null
$keyAId = $null; $keyBId = $null; $quotaId = $null
$keyAPlain = $null; $keyBPlain = $null

try {
  Write-Host "[0] 登录" -ForegroundColor Cyan
  $login = Invoke-RestMethod -Uri "$Api/auth/login" -Method Post -ContentType "application/json" -Body (@{ type = "password"; username = $User; password = $Pass } | ConvertTo-Json -Compress)
  if ($login.code -ne 0 -or -not $login.data.accessToken) { throw ("登录失败: " + ($login | ConvertTo-Json -Compress)) }
  $H = @{ Authorization = "Bearer " + $login.data.accessToken }
  Ok "login (accessToken)"

  Write-Host "[1] API Key 生命周期：建 / 读 / 停用 / 停用后对外被拒" -ForegroundColor Cyan
  $ka = Post-Json "/ragapis/keys" @{ name = ($keyName + "-A"); scopes = "chat"; kbIds = @(); quotaDaily = 100; enabled = $true }
  $keyAId = $ka.data.id; $keyAPlain = $ka.data.key
  if ($keyAPlain -like "sk-*") { Ok ("create key A 返回一次性明文 sk- 开头 (prefix=" + $ka.data.keyPrefix + ")") }
  else { Bad "create key A 明文应以 sk- 开头" ("key=" + $keyAPlain) }

  $ga = Get-Json "/ragapis/keys/$keyAId"
  if ($ga.data.id -eq $keyAId -and $ga.data.enabled -eq $true -and $ga.data.scopes -eq "chat") { Ok "GET key A 可读且 enabled=true / scopes=chat" }
  else { Bad "GET key A" ($ga | ConvertTo-Json -Depth 8 -Compress) }

  $ua = Put-Json "/ragapis/keys/$keyAId" @{ name = ($keyName + "-A"); scopes = "chat"; kbIds = @(); quotaDaily = 100; enabled = $false }
  if ($ua.data.enabled -eq $false) { Ok "PUT key A enabled=false 回显 false" } else { Bad "PUT key A 期望回显 enabled=false" ($ua | ConvertTo-Json -Depth 8 -Compress) }

  # 停用 key 调对外匿名端点：鉴权先于模型解析 -> 401 invalid_api_key（无需真模型）。
  $kh = @{ Authorization = "Bearer " + $keyAPlain }
  $chat = Post-Raw "/v1/chat/completions" @{ model = "x"; messages = @(@{ role = "user"; content = "hi" }) } $kh
  $s = StatusOf $chat
  if ($s -eq 401 -or $s -eq 403) { Ok ("停用 key 调 /v1/chat/completions 被拒 (status=" + $s + ")") }
  else { Bad "停用 key 应 401/403" ("status=" + $s + " body=" + $chat.Content) }

  Write-Host "[2] 密钥轮换：新建 B 与 A 明文不同；删 A 后 GET A 404" -ForegroundColor Cyan
  $kb = Post-Json "/ragapis/keys" @{ name = ($keyName + "-B"); scopes = "chat"; kbIds = @(); quotaDaily = 100; enabled = $true }
  $keyBId = $kb.data.id; $keyBPlain = $kb.data.key
  if ($keyBPlain -like "sk-*" -and $keyBPlain -ne $keyAPlain) { Ok "create key B 明文 sk- 开头且与 A 不同" }
  else { Bad "key B 明文应与 A 不同且 sk- 开头" ("B=" + $keyBPlain + " A=" + $keyAPlain) }

  # 轮换 key B：返回新明文（sk- 开头、与旧不同、id 不变），旧明文对外立即失效（401），元数据保留。
  $rot = Post-Json ("/ragapis/keys/" + $keyBId + "/rotate") @{}
  $keyBNew = $rot.data.key
  if ($keyBNew -like "sk-*" -and $keyBNew -ne $keyBPlain -and $rot.data.id -eq $keyBId) { Ok "rotate key B 返回新明文且与旧不同（id 不变）" }
  else { Bad "rotate key B" ($rot | ConvertTo-Json -Depth 8 -Compress) }

  $oldB = Post-Raw "/v1/chat/completions" @{ model = "x"; messages = @(@{ role = "user"; content = "hi" }) } @{ Authorization = "Bearer " + $keyBPlain }
  $s = StatusOf $oldB
  if ($s -eq 401) { Ok "轮换后旧 key B 调 /v1 被拒 401" } else { Bad "轮换后旧 key 应 401" ("status=" + $s + " body=" + $oldB.Content) }

  $gRot = Get-Json "/ragapis/keys/$keyBId"
  $expPrefix = $keyBNew.Substring(0, [Math]::Min(8, $keyBNew.Length))
  if ($gRot.data.keyPrefix -eq $expPrefix -and $gRot.data.enabled -eq $true) { Ok "rotate 后 GET key B keyPrefix 为新明文前缀" }
  else { Bad "rotate 后 GET key B keyPrefix" ($gRot | ConvertTo-Json -Depth 8 -Compress) }

  $null = Del-Raw "/ragapis/keys/$keyAId"
  $s = StatusOf (Get-Raw "/ragapis/keys/$keyAId")
  if ($s -eq 404) { Ok "DELETE key A 后 GET A 404" } else { Bad "删除 A 后 GET 期望 404" ("status=" + $s) }

  Write-Host "[3] 配额 CRUD（scope=user, refId 每轮唯一）" -ForegroundColor Cyan
  $qc = Post-Json "/ragapis/quotas" @{ scope = "user"; refId = $ref; dailyRequests = 1; dailyTokens = 0; enabled = $true }
  $quotaId = $qc.data.id
  if ($qc.data.scope -eq "user" -and $qc.data.refId -eq $ref -and (AsInt64 $qc.data.dailyRequests) -eq 1) { Ok ("create quota (refId=" + $ref + ", dailyRequests=1)") }
  else { Bad "create quota" ($qc | ConvertTo-Json -Depth 8 -Compress) }

  $ql = Get-Json ("/ragapis/quotas?keyword=" + $ref + "&page=1&pageSize=50")
  $found = $false; foreach ($row in $ql.data.list) { if ($row.id -eq $quotaId) { $found = $true } }
  if ($found) { Ok "GET /ragapis/quotas 列表含新建配额" } else { Bad "配额列表未含新建项" ($ql | ConvertTo-Json -Depth 8 -Compress) }

  $qg = Get-Json "/ragapis/quotas/$quotaId"
  if ($qg.data.id -eq $quotaId -and (AsInt64 $qg.data.dailyRequests) -eq 1) { Ok "GET quota 详情 dailyRequests=1" } else { Bad "GET quota 详情" ($qg | ConvertTo-Json -Depth 8 -Compress) }

  $qu = Put-Json "/ragapis/quotas/$quotaId" @{ scope = "user"; refId = $ref; dailyRequests = 2; dailyTokens = 0; enabled = $true }
  if ((AsInt64 $qu.data.dailyRequests) -eq 2) { Ok "PUT quota dailyRequests=2 回显 2" } else { Bad "PUT quota 期望回显 2" ($qu | ConvertTo-Json -Depth 8 -Compress) }

  $null = Del-Raw "/ragapis/quotas/$quotaId"
  $s = StatusOf (Get-Raw "/ragapis/quotas/$quotaId")
  if ($s -eq 404) { Ok "DELETE quota 后 GET 404" } else { Bad "删除 quota 后 GET 期望 404" ("status=" + $s) }

  Write-Host "[4] 负例：非法 scope" -ForegroundColor Cyan
  $neg = Post-Raw "/ragapis/quotas" @{ scope = "nope"; refId = $ref; dailyRequests = 1; enabled = $true } $H
  $s = StatusOf $neg
  if ($s -eq 400) { Ok "POST /ragapis/quotas 非法 scope -> 400" } else { Bad "非法 scope 期望 400" ("status=" + $s + " body=" + $neg.Content) }

  Write-Host "[5] 用量看板" -ForegroundColor Cyan
  $us = Get-Raw "/ragapis/usage"
  $usj = $null; try { $usj = $us.Content | ConvertFrom-Json } catch {}
  $props = @()
  if ($null -ne $usj -and $null -ne $usj.data) { $props = @($usj.data.PSObject.Properties.Name) }
  if ((StatusOf $us) -eq 200 -and ($props -contains "rows") -and ($props -contains "sum")) { Ok ("GET /ragapis/usage 200 且 rows/sum 可读 (rows=" + @($usj.data.rows).Count + ")") }
  else { Bad "GET /ragapis/usage 结构" ("status=" + (StatusOf $us) + " body=" + $us.Content) }

  Write-Host "[6] 匿名访问控制面应被拒" -ForegroundColor Cyan
  $anon = Get-RawNoAuth "/ragapis/keys"
  $s = StatusOf $anon
  if ($s -eq 401) { Ok "匿名 GET /ragapis/keys -> 401" } else { Bad "匿名 GET /ragapis/keys 期望 401" ("status=" + $s) }
}
catch { Bad "fatal" $_.Exception.Message }
finally {
  Write-Host "[7] 清理与复查" -ForegroundColor Cyan
  try {
    if ($keyBId) { $null = Del-Raw ("/ragapis/keys/" + $keyBId) }
    if ($keyAId) { $null = Del-Raw ("/ragapis/keys/" + $keyAId) }
    if ($quotaId) { $null = Del-Raw ("/ragapis/quotas/" + $quotaId) }

    $left = 0
    if ($keyAId) { if ((StatusOf (Get-Raw ("/ragapis/keys/" + $keyAId))) -ne 404) { $left++ } }
    if ($keyBId) { if ((StatusOf (Get-Raw ("/ragapis/keys/" + $keyBId))) -ne 404) { $left++ } }
    if ($quotaId) { if ((StatusOf (Get-Raw ("/ragapis/quotas/" + $quotaId))) -ne 404) { $left++ } }
    if ($H) {
      $kl = Get-Json ("/ragapis/keys?keyword=" + $stamp + "&page=1&pageSize=50")
      if ((AsInt64 $kl.data.total) -ne 0) { $left++ }
      $ql2 = Get-Json ("/ragapis/quotas?keyword=" + $ref + "&page=1&pageSize=50")
      if ((AsInt64 $ql2.data.total) -ne 0) { $left++ }
    }
    if ($left -eq 0) { Ok "cleanup (0 leftover)" } else { Bad "cleanup" ("仍有 " + $left + " 项残留") }
  } catch { Bad "cleanup" $_.Exception.Message }
}

Write-Host ""
Write-Host ("== contract-ragapi-admin: PASS=" + $script:okN + " FAIL=" + $script:badN + " ==")
if ($script:badN -gt 0) { exit 1 }