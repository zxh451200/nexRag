# contract-archive.ps1 —— 会话 / 消息归档契约自证（真实后端）：
#   GET /ragchats/archive/stats、POST /ragchats/archive/run、POST /ragchats/archive/purge、鉴权。
# 建会话 -> 落一条消息（stream，无模型也会持久化用户消息并刷新 last_message_at）-> 归档 -> 断言 -> 清理。
# 用法：pwsh -File internal/deploy/rag/tools/contract-archive.ps1
param(
  [string]$BaseUrl = "http://127.0.0.1:18080",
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
  if ($null -ne $body) { $p.Body = ($body | ConvertTo-Json -Depth 16 -Compress); $p.ContentType = "application/json" }
  $r = Invoke-WebRequest @p
  $j = $null; try { $j = $r.Content | ConvertFrom-Json } catch {}
  [pscustomobject]@{ Status = [int]$r.StatusCode; Raw = $r.Content; Json = $j }
}

$login = Req POST "$Api/auth/login" @{ type = "password"; username = $User; password = $Pass }
if ($login.Status -ne 200) { throw "登录失败: " + $login.Raw }
$H = @{ Authorization = "Bearer " + $login.Json.data.accessToken }
Ok "login"

$convId = $null
try {
  $s0 = Req GET "$Api/ragchats/archive/stats" $null $H
  if ($s0.Status -eq 200 -and $null -ne $s0.Json.data.liveMessages) {
    Ok ("stats：" + $s0.Json.data.archivedConversations + " 已归档会话 / " + $s0.Json.data.liveMessages + " 在线消息")
  } else { Bad "stats" ($s0.Status.ToString() + " " + $s0.Raw) }

  $conv = Req POST "$Api/ragchats/conversations" @{ title = "archive-smoke" } $H
  if ($conv.Status -ne 200) { throw "建会话失败: " + $conv.Raw }
  $convId = $conv.Json.data.id
  Ok ("建会话 ($convId)")

  Req POST "$Api/ragchats/stream" @{ conversationId = $convId; question = "archive smoke question" } $H | Out-Null
  $det = Req GET "$Api/ragchats/conversations/$convId" $null $H
  $msgCount = @($det.Json.data.messages).Count
  Write-Host ("    会话消息数 = " + $msgCount) -ForegroundColor DarkGray

  $run = Req POST "$Api/ragchats/archive/run" @{ beforeDays = 0; limit = 50 } $H
  if ($run.Status -eq 200 -and $null -ne $run.Json.data.conversations -and $null -ne $run.Json.data.messages) {
    Ok ("归档 run：会话 " + $run.Json.data.conversations + " / 消息 " + $run.Json.data.messages)
    if ($msgCount -gt 0) {
      if ([int]$run.Json.data.messages -ge 1) { Ok "归档搬移了消息" } else { Bad "应搬移消息" ($run.Json.data.messages) }
    }
  } else { Bad "archive/run" ($run.Status.ToString() + " " + $run.Raw) }

  $purge = Req POST "$Api/ragchats/archive/purge" @{ keepDays = 0 } $H
  if ($purge.Status -eq 200 -and $null -ne $purge.Json.data.purged) { Ok ("清理 purge：" + $purge.Json.data.purged + " 行") }
  else { Bad "archive/purge" ($purge.Status.ToString() + " " + $purge.Raw) }

  $anon = Req GET "$Api/ragchats/archive/stats" $null $null
  if ($anon.Status -eq 401) { Ok "无 token 拒绝 (401)" } else { Bad "鉴权" ("期望 401，实得 " + $anon.Status) }
}
finally {
  if ($convId) { Req DELETE "$Api/ragchats/conversations/$convId" $null $H | Out-Null }
  Write-Host "  [cleanup] 删除测试会话"
}

Write-Host ("`n== contract-archive: PASS=" + $script:okN + " FAIL=" + $script:badN + " ==")
if ($script:badN -gt 0) { exit 1 }