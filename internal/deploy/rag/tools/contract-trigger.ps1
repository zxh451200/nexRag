# contract-trigger.ps1 —— 工作流触发器契约自证（真实后端）：
#   定时器手动触发 / 触发记录 / Webhook 入站（含密钥校验）/ 事件触发器创建 / 非法事件名拒绝 / 鉴权。
# 用法：pwsh -File internal/deploy/rag/tools/contract-trigger.ps1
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

$created = @{ workflows = @(); triggers = @() }
try {
  $graph = @{ nodes = @(
      @{ id = "start"; type = "start"; data = @{} },
      @{ id = "end"; type = "end"; data = @{ output = "触发:{{question}}" } }
    ); edges = @( @{ id = "e1"; source = "start"; target = "end" } ) }
  $wf = Req POST "$Api/ragorches/workflows" @{ name = "ct-wf"; graph = $graph; enabled = $true } $H
  if ($wf.Status -ne 200) { throw "建工作流失败: " + $wf.Raw }
  $wfId = $wf.Json.data.id; $created.workflows += $wfId
  Ok ("建工作流 ($wfId)")

  $st = Req POST "$Api/ragorches/triggers" @{ name = "ct-schedule"; kind = "schedule"; intervalSec = 3600; target = "$wfId"; question = "tick"; enabled = $true } $H
  if ($st.Status -ne 200) { throw "建定时触发器失败: " + $st.Raw }
  $stId = $st.Json.data.id; $created.triggers += $stId
  Ok ("建定时触发器 ($stId)")

  $fire = Req POST "$Api/ragorches/triggers/$stId/fire" @{ question = "manual-q" } $H
  if ($fire.Status -eq 200 -and $fire.Json.data.status -eq "success") { Ok ("手动触发 status=success, message=" + ([string]$fire.Json.data.message)) }
  else { Bad "手动触发" ($fire.Status.ToString() + " " + $fire.Raw) }

  $logs = Req GET "$Api/ragorches/triggers/$stId/logs" $null $H
  if ($logs.Status -eq 200 -and [int]$logs.Json.data.total -ge 1) { Ok ("触发记录 total=" + $logs.Json.data.total) }
  else { Bad "触发记录" ($logs.Status.ToString() + " " + $logs.Raw) }

  $cr = Req POST "$Api/ragorches/triggers" @{ name = "ct-cron"; kind = "schedule"; cron = "*/5 * * * *"; target = "$wfId"; question = "cron"; enabled = $true } $H
  if ($cr.Status -eq 200 -and $null -ne $cr.Json.data.nextFireAt) { $created.triggers += $cr.Json.data.id; Ok ("建 cron 触发器, nextFireAt=" + $cr.Json.data.nextFireAt) }
  else { Bad "建 cron 触发器" ($cr.Status.ToString() + " " + $cr.Raw) }

  $crBad = Req POST "$Api/ragorches/triggers" @{ name = "ct-cron-bad"; kind = "schedule"; cron = "bad expr"; target = "$wfId" } $H
  if ($crBad.Status -eq 400) { Ok "非法 cron 拒绝 (400)" } else { Bad "cron 校验" ("期望 400，实得 " + $crBad.Status) }

  $hookSecret = "smoke-secret-123"
  $wh = Req POST "$Api/ragorches/triggers" @{ name = "ct-webhook"; kind = "webhook"; target = "$wfId"; question = "hook"; secret = $hookSecret; enabled = $true } $H
  if ($wh.Status -ne 200) { throw "建 Webhook 触发器失败: " + $wh.Raw }
  $whId = $wh.Json.data.id; $created.triggers += $whId
  Ok ("建 Webhook 触发器 ($whId)")

  $hit = Req POST "$Api/ragorches/triggers/$whId/hook" @{ question = "from-hook" } @{ "X-Rag-Trigger-Secret" = $hookSecret }
  if ($hit.Status -eq 200 -and $hit.Json.data.status -eq "success") { Ok "Webhook 命中 status=success" }
  else { Bad "Webhook 命中" ($hit.Status.ToString() + " " + $hit.Raw) }

  $badHook = Req POST "$Api/ragorches/triggers/$whId/hook" @{ question = "x" } @{ "X-Rag-Trigger-Secret" = "wrong" }
  if ($badHook.Status -eq 401) { Ok "Webhook 密钥错误拒绝 (401)" } else { Bad "Webhook 鉴权" ("期望 401，实得 " + $badHook.Status) }

  $ev = Req POST "$Api/ragorches/triggers" @{ name = "ct-event"; kind = "event"; event = "user.created"; target = "$wfId"; question = "evt"; enabled = $true } $H
  if ($ev.Status -eq 200) { $created.triggers += $ev.Json.data.id; Ok "建事件触发器" } else { Bad "建事件触发器" ($ev.Status.ToString() + " " + $ev.Raw) }

  $evBad = Req POST "$Api/ragorches/triggers" @{ name = "ct-event-bad"; kind = "event"; event = "nope.nope"; target = "$wfId" } $H
  if ($evBad.Status -eq 400) { Ok "非法事件名拒绝 (400)" } else { Bad "事件名校验" ("期望 400，实得 " + $evBad.Status) }

  $list = Req GET "$Api/ragorches/triggers" $null $H
  if ($list.Status -eq 200 -and $null -ne $list.Json.data.list) { Ok ("触发器列表 total=" + $list.Json.data.total) } else { Bad "触发器列表" ($list.Status.ToString() + " " + $list.Raw) }

  $anon = Req GET "$Api/ragorches/triggers" $null $null
  if ($anon.Status -eq 401) { Ok "无 token 拒绝 (401)" } else { Bad "鉴权" ("期望 401，实得 " + $anon.Status) }
}
finally {
  foreach ($id in $created.triggers) { Req DELETE "$Api/ragorches/triggers/$id" $null $H | Out-Null }
  foreach ($id in $created.workflows) { Req DELETE "$Api/ragorches/workflows/$id" $null $H | Out-Null }
  Write-Host ("  [cleanup] 删除触发器 " + $created.triggers.Count + " 个、工作流 " + $created.workflows.Count + " 个")
}

Write-Host ("`n== contract-trigger: PASS=" + $script:okN + " FAIL=" + $script:badN + " ==")
if ($script:badN -gt 0) { exit 1 }