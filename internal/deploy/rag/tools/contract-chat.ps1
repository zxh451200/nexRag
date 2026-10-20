# contract-chat.ps1 —— ragchat 控制面端到端契约（真实后端 + 真实 MySQL）。
#
# 覆盖 ragchat 未被既有契约覆盖的控制面：
#   ① 会话 CRUD：GET 列表 / POST 建会话 / GET 详情 / DELETE 删除 + 详情 404 + 匿名 401；
#   ② 消息：POST /ragchats/stream 落库用户消息（无模型也会持久化）后取 messageId；
#   ③ 反馈：POST /ragchats/messages/:id/feedback（up）后详情回显 + 非法 rating 400 + 未知消息 404；
#   ④ 转人工工单：建单 / 列表 / 改状态（processing、closed+指派）/ 非法状态 400 / 未知工单 404；
#   ⑤ 提示词模板：CRUD + 缺 name 400 + 未知 id 404；
#   ⑥ 归档概览：GET /ragchats/archive/stats（run/purge 由 contract-archive.ps1 覆盖）；
#   ⑦ 标注回复：/ragdocs/annotations（ragdoc 模块）CRUD + 非法 status 400 + 未知 id 404。
# finally 清理全部资源并复查 0 残留；工单无删除接口，用本机 mysql.exe 兜底清库（不可用时如实 Note）。
#
# 前置：① nexadmin-server 在 -BaseUrl；② 本机 MySQL（phpStudy 127.0.0.1:3306）；③ 超管可登录。
# 用法：$env:NEXADMIN_SERVER_PORT='18086'; <起服务>; pwsh -File internal/deploy/rag/tools/contract-chat.ps1
param(
  [string]$BaseUrl = "http://127.0.0.1:18080",
  [string]$User    = "admin",
  [string]$Pass    = "Admin@12345"
)
$ErrorActionPreference = "Stop"
$Api = $BaseUrl.TrimEnd("/") + "/api/v1"
$script:okN = 0; $script:badN = 0; $script:skipN = 0
function Ok($m){ $script:okN++; Write-Host ("  [PASS] " + $m) -ForegroundColor Green }
function Bad($m, $e){ $script:badN++; Write-Host ("  [FAIL] " + $m + " :: " + $e) -ForegroundColor Red }
function Note($m){ Write-Host ("  [note] " + $m) -ForegroundColor DarkGray }
function Skip($m){ $script:skipN++; Write-Host ("  [SKIP] " + $m) -ForegroundColor Yellow }

$stamp      = Get-Date -Format "MMddHHmmss"
$convTitle  = "chat-smoke-conv-" + $stamp
$promptName = "chat-smoke-prompt-" + $stamp
$promptName2 = "chat-smoke-prompt2-" + $stamp
$ticketQ    = "chat-smoke ticket " + $stamp
$annQ       = "chat-smoke annotation " + $stamp
$unknownId  = "999999999999999999"
$mysqlExe = if ($env:NEXRAG_MYSQL_EXE) { $env:NEXRAG_MYSQL_EXE }
  elseif (Test-Path 'D:\chengxu\phpstudy_pro\Extensions\MySQL8.0.12\bin\mysql.exe') { 'D:\chengxu\phpstudy_pro\Extensions\MySQL8.0.12\bin\mysql.exe' }
  else { (Get-Command mysql -ErrorAction SilentlyContinue).Source }

$convId = $null; $msgId = $null; $ticketId = $null; $promptId = $null; $annId = $null
$H = $null

function Get-J($u, $h){ Invoke-RestMethod -Uri ("$Api$u") -Method Get -Headers $h }
function Get-W($u, $h){ Invoke-WebRequest -Uri ("$Api$u") -Method Get -Headers $h -SkipHttpErrorCheck -TimeoutSec 60 }
function Post-J($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-RestMethod -Uri ("$Api$u") -Method Post -Headers $h -Body $b -ContentType "application/json"
}
function Put-J($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-RestMethod -Uri ("$Api$u") -Method Put -Headers $h -Body $b -ContentType "application/json"
}
function Post-W($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-WebRequest -Uri ("$Api$u") -Method Post -Headers $h -Body $b -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 60
}
function Del-W($u, $h){ Invoke-WebRequest -Uri ("$Api$u") -Method Delete -Headers $h -SkipHttpErrorCheck -TimeoutSec 60 }
# 工单无删除接口：本机 mysql.exe 兜底清库（长选项，短选项会被 PowerShell 参数绑定拆坏）。
function Sql-Del($sql){
  $exe = $mysqlExe
  if (-not (Test-Path $exe)) {
    $c = Get-Command mysql -ErrorAction SilentlyContinue
    if ($c) { $exe = $c.Source } else { return $false }
  }
  & $exe --host=127.0.0.1 --port=3306 --user=root --password=123456 --protocol=tcp nexrag -e $sql 2>$null | Out-Null
  return ($LASTEXITCODE -eq 0)
}
# 在分页列表里按 id 命中计数；非 200 返回 -1。
function In-List($u, $id, $h){
  $r = Get-W $u $h
  if ([int]$r.StatusCode -ne 200) { return -1 }
  $arr = ($r.Content | ConvertFrom-Json).data.list
  return @($arr | Where-Object { [string]$_.id -eq [string]$id }).Count
}
function Put-W($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-WebRequest -Uri ("$Api$u") -Method Put -Headers $h -Body $b -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 60
}
try {
  # ---- 登录超管 ----
  $loginBody = @{ type="password"; username=$User; password=$Pass } | ConvertTo-Json -Compress
  $login = Invoke-RestMethod -Uri "$Api/auth/login" -Method Post -Body $loginBody -ContentType "application/json"
  if ($login.code -ne 0 -or -not $login.data.accessToken) { throw ("登录失败: " + ($login | ConvertTo-Json -Compress)) }
  $H = @{ Authorization = "Bearer " + $login.data.accessToken }
  Ok "login (超管)"

  # ---- ① 会话 CRUD ----
  Write-Host "[1] 会话 CRUD" -ForegroundColor Cyan
  $lst = Get-W "/ragchats/conversations?page=1&pageSize=50" $H
  if ([int]$lst.StatusCode -eq 200 -and $null -ne ($lst.Content | ConvertFrom-Json).data.list) { Ok "GET /ragchats/conversations (分页)" }
  else { Bad "GET /ragchats/conversations" ($lst.StatusCode.ToString() + " " + $lst.Content) }

  $cv = Post-J "/ragchats/conversations" @{ title=$convTitle; kbIds=@() } $H
  if ($cv.code -eq 0 -and $cv.data.id) { $convId = [string]$cv.data.id; Ok ("建会话 (" + $convId + ")") }
  else { throw ("建会话失败: " + ($cv | ConvertTo-Json -Compress)) }
  if ($cv.data.title -eq $convTitle -and $cv.data.status -eq "active") { Ok "建会话回显 title/status=active" }
  else { Bad "建会话回显" ("title=" + $cv.data.title + " status=" + $cv.data.status) }

  $det = Get-W ("/ragchats/conversations/" + $convId) $H
  $detJ = $det.Content | ConvertFrom-Json
  if ([int]$det.StatusCode -eq 200 -and [string]$detJ.data.conversation.id -eq $convId) { Ok "GET 会话详情 (conversation.id 一致)" }
  else { Bad "GET 会话详情" ($det.StatusCode.ToString() + " " + $det.Content) }

  $hit = In-List ("/ragchats/conversations?keyword=" + $convTitle + "&page=1&pageSize=50") $convId $H
  if ($hit -ge 1) { Ok "会话列表按 keyword 命中" } else { Bad "会话列表按 keyword 命中" ("hit=" + $hit) }

  $nf = Get-W ("/ragchats/conversations/" + $unknownId) $H
  if ([int]$nf.StatusCode -eq 404) { Ok "未知会话详情 -> 404" } else { Bad "未知会话详情应 404" ("status=" + $nf.StatusCode) }

  $anon = Invoke-WebRequest -Uri "$Api/ragchats/conversations" -SkipHttpErrorCheck -TimeoutSec 30
  if ([int]$anon.StatusCode -eq 401) { Ok "匿名访问 /ragchats/conversations -> 401" } else { Bad "匿名访问应 401" ("status=" + $anon.StatusCode) }

  # ---- ② 消息（stream 落库用户消息）----
  Write-Host "[2] 消息 / 反馈" -ForegroundColor Cyan
  $st = Post-W "/ragchats/stream" @{ conversationId=$convId; question=("chat smoke question " + $stamp) } $H
  if ([int]$st.StatusCode -eq 200) { Ok "POST /ragchats/stream (SSE 200)" } else { Bad "POST /ragchats/stream" ("status=" + $st.StatusCode) }

  $det2 = Get-W ("/ragchats/conversations/" + $convId) $H
  $msgs = @(($det2.Content | ConvertFrom-Json).data.messages)
  $userMsg = @($msgs | Where-Object { $_.role -eq "user" })
  if ($userMsg.Count -ge 1) { $msgId = [string]$userMsg[0].id; Ok ("消息落库 (" + $msgs.Count + " 条, messageId=" + $msgId + ")") }
  else { Bad "消息落库" ("messages=" + $msgs.Count) }

  # ---- ③ 反馈 ----
  if ($msgId) {
    $fb = Post-J ("/ragchats/messages/" + $msgId + "/feedback") @{ rating="up"; comment="chat-smoke" } $H
    if ($fb.code -eq 0) { Ok "消息反馈 up -> 200" } else { Bad "消息反馈 up" ($fb | ConvertTo-Json -Compress) }
    $det3 = Get-W ("/ragchats/conversations/" + $convId) $H
    $mm = @(($det3.Content | ConvertFrom-Json).data.messages | Where-Object { [string]$_.id -eq $msgId })
    if ($mm.Count -eq 1 -and $mm[0].feedback -eq "up") { Ok "反馈回显 feedback=up" } else { Bad "反馈回显" ($mm[0].feedback) }
    $fbn = Post-W ("/ragchats/messages/" + $msgId + "/feedback") @{ rating="sideways" } $H
    if ([int]$fbn.StatusCode -eq 400) { Ok "非法 rating -> 400" } else { Bad "非法 rating 应 400" ("status=" + $fbn.StatusCode) }
    $fbu = Post-W ("/ragchats/messages/" + $unknownId + "/feedback") @{ rating="up" } $H
    if ([int]$fbu.StatusCode -eq 404) { Ok "未知消息反馈 -> 404" } else { Bad "未知消息反馈应 404" ("status=" + $fbu.StatusCode) }
  } else { Skip "反馈（无 messageId）" }

  # ---- ④ 转人工工单 ----
  Write-Host "[3] 转人工工单" -ForegroundColor Cyan
  $tk = Post-J ("/ragchats/conversations/" + $convId + "/ticket") @{ question=$ticketQ; note="chat-smoke note" } $H
  if ($tk.code -eq 0 -and $tk.data.id) { $ticketId = [string]$tk.data.id; Ok ("建工单 (" + $ticketId + ")") }
  else { Bad "建工单" ($tk | ConvertTo-Json -Compress) }
  if ($tk.data.status -eq "open" -and $tk.data.channel -eq "web") { Ok "工单回显 status=open/channel=web" } else { Bad "工单回显" ("status=" + $tk.data.status + " channel=" + $tk.data.channel) }
  if ([string]$tk.data.conversationId -eq $convId) { Ok "工单 conversationId 一致" } else { Bad "工单 conversationId" ([string]$tk.data.conversationId) }

  $thit = In-List ("/ragchats/tickets?status=open&keyword=" + $stamp + "&page=1&pageSize=50") $ticketId $H
  if ($thit -ge 1) { Ok "工单列表按 status/keyword 命中" } else { Bad "工单列表命中" ("hit=" + $thit) }

  $tu = Put-J ("/ragchats/tickets/" + $ticketId) @{ status="processing" } $H
  if ($tu.code -eq 0 -and $tu.data.status -eq "processing") { Ok "工单改状态 -> processing" } else { Bad "工单改状态" ($tu | ConvertTo-Json -Compress) }
  $tu2 = Put-J ("/ragchats/tickets/" + $ticketId) @{ status="closed"; assigneeId="1" } $H
  if ($tu2.code -eq 0 -and $tu2.data.status -eq "closed" -and [string]$tu2.data.assigneeId -eq "1") { Ok "工单 closed + 指派 assigneeId=1" } else { Bad "工单 closed+指派" ($tu2 | ConvertTo-Json -Compress) }
  $tub = Put-W ("/ragchats/tickets/" + $ticketId) @{ status="bogus" } $H
  if ([int]$tub.StatusCode -eq 400) { Ok "非法工单状态 -> 400" } else { Bad "非法工单状态应 400" ("status=" + $tub.StatusCode) }
  $tun = Put-W ("/ragchats/tickets/" + $unknownId) @{ status="closed" } $H
  if ([int]$tun.StatusCode -eq 404) { Ok "未知工单改状态 -> 404" } else { Bad "未知工单应 404" ("status=" + $tun.StatusCode) }

  # ---- ⑤ 提示词模板 ----
  Write-Host "[4] 提示词模板" -ForegroundColor Cyan
  $pr = Post-J "/ragchats/prompts" @{ name=$promptName; scene="chat"; systemPrompt="你是助手"; enabled=$true } $H
  if ($pr.code -eq 0 -and $pr.data.id) { $promptId = [string]$pr.data.id; Ok ("建模板 (" + $promptId + ")") }
  else { Bad "建模板" ($pr | ConvertTo-Json -Compress) }
  if ($pr.data.name -eq $promptName -and $pr.data.enabled -eq $true) { Ok "模板回显 name/enabled=true" } else { Bad "模板回显" ($pr | ConvertTo-Json -Compress) }
  $pl = Get-W "/ragchats/prompts" $H
  $parr = @(($pl.Content | ConvertFrom-Json).data)
  $pin = @($parr | Where-Object { [string]$_.id -eq $promptId }).Count
  if ($pin -ge 1) { Ok "模板列表命中" } else { Bad "模板列表命中" ("count=" + $parr.Count) }
  $pu = Put-J ("/ragchats/prompts/" + $promptId) @{ name=$promptName2; scene="hr"; systemPrompt="你是HR"; enabled=$false } $H
  if ($pu.code -eq 0 -and $pu.data.name -eq $promptName2 -and $pu.data.enabled -eq $false) { Ok "模板更新 name/enabled=false" } else { Bad "模板更新" ($pu | ConvertTo-Json -Compress) }
  $pbad = Post-W "/ragchats/prompts" @{ scene="x" } $H
  if ([int]$pbad.StatusCode -eq 400) { Ok "模板缺 name -> 400" } else { Bad "模板缺 name 应 400" ("status=" + $pbad.StatusCode) }
  $pdel = Del-W ("/ragchats/prompts/" + $promptId) $H
  if ([int]$pdel.StatusCode -eq 200) { Ok "删模板 -> 200" } else { Bad "删模板" ("status=" + $pdel.StatusCode) }
  $pl2 = Get-W "/ragchats/prompts" $H
  $parr2 = @(($pl2.Content | ConvertFrom-Json).data)
  $pin2 = @($parr2 | Where-Object { [string]$_.id -eq $promptId }).Count
  if ($pin2 -eq 0) { Ok "删后模板列表不含" } else { Bad "删后仍含" ("count=" + $pin2) }

  # ---- ⑥ 归档概览（只读；run/purge 见 contract-archive）----
  Write-Host "[5] 归档概览" -ForegroundColor Cyan
  $as = Get-W "/ragchats/archive/stats" $H
  $asJ = $as.Content | ConvertFrom-Json
  if ([int]$as.StatusCode -eq 200 -and $null -ne $asJ.data.liveMessages) { Ok ("archive/stats (live=" + $asJ.data.liveMessages + ")") } else { Bad "archive/stats" ($as.StatusCode.ToString() + " " + $as.Content) }

  # ---- ⑦ 标注回复（ragdoc 模块）----
  Write-Host "[6] 标注回复 (ragdoc)" -ForegroundColor Cyan
  $an = Post-J "/ragdocs/annotations" @{ messageId=$msgId; question=$annQ; answer="raw answer"; corrected="corrected answer"; status="pending" } $H
  if ($an.code -eq 0 -and $an.data.id) { $annId = [string]$an.data.id; Ok ("建标注 (" + $annId + ")") }
  else { Bad "建标注" ($an | ConvertTo-Json -Compress) }
  if ($an.data.status -eq "pending") { Ok "标注 status=pending" } else { Bad "标注 status" ($an.data.status) }
  $ahit = In-List ("/ragdocs/annotations?keyword=" + $stamp + "&page=1&pageSize=50") $annId $H
  if ($ahit -ge 1) { Ok "标注列表按 keyword 命中" } else { Bad "标注列表命中" ("hit=" + $ahit) }
  $au = Put-J ("/ragdocs/annotations/" + $annId) @{ question=$annQ; answer="raw2"; corrected="corrected2"; status="done" } $H
  if ($au.code -eq 0 -and $au.data.status -eq "done" -and $au.data.corrected -eq "corrected2") { Ok "标注更新 -> done" } else { Bad "标注更新" ($au | ConvertTo-Json -Compress) }
  $anbad = Post-W "/ragdocs/annotations" @{ question="q"; status="bogus" } $H
  if ([int]$anbad.StatusCode -eq 400) { Ok "标注非法 status -> 400" } else { Bad "标注非法 status 应 400" ("status=" + $anbad.StatusCode) }
  $anmiss = Post-W "/ragdocs/annotations" @{ answer="x" } $H
  if ([int]$anmiss.StatusCode -eq 400) { Ok "标注缺 question -> 400" } else { Bad "标注缺 question 应 400" ("status=" + $anmiss.StatusCode) }
  $anun = Put-W ("/ragdocs/annotations/" + $unknownId) @{ question="q" } $H
  if ([int]$anun.StatusCode -eq 404) { Ok "未知标注更新 -> 404" } else { Bad "未知标注应 404" ("status=" + $anun.StatusCode) }
  $andel = Del-W ("/ragdocs/annotations/" + $annId) $H
  if ([int]$andel.StatusCode -eq 200) { Ok "删标注 -> 200" } else { Bad "删标注" ("status=" + $andel.StatusCode) }
}
catch { Bad "fatal" $_.Exception.Message }
finally {
  Write-Host "[7] 清理与复查" -ForegroundColor Cyan
  try {
    if ($convId)   { Del-W ("/ragchats/conversations/" + $convId) $H | Out-Null }
    if ($promptId) { Del-W ("/ragchats/prompts/" + $promptId) $H | Out-Null }
    if ($annId)    { Del-W ("/ragdocs/annotations/" + $annId) $H | Out-Null }
    $tkCleaned = $true
    if ($ticketId) {
      $tkCleaned = Sql-Del ("DELETE FROM biz_rag_ticket WHERE id=" + $ticketId)
      if (-not $tkCleaned) { Note "工单清理：mysql.exe 不可用，可能残留 1 行 biz_rag_ticket" }
    }

    $left = 0
    if ($convId) { if ([int](Get-W ("/ragchats/conversations/" + $convId) $H).StatusCode -ne 404) { $left++ } }
    if ($ticketId) {
      $tl = Get-W ("/ragchats/tickets?keyword=" + $stamp + "&page=1&pageSize=50") $H
      $tleft = if ([int]$tl.StatusCode -eq 200) { @((($tl.Content | ConvertFrom-Json).data.list)).Count } else { -1 }
      if ($tleft -ne 0) { $left++ }
    }
    if ($promptId) {
      $plc = Get-W "/ragchats/prompts" $H
      $pc = if ([int]$plc.StatusCode -eq 200) { @((($plc.Content | ConvertFrom-Json).data) | Where-Object { [string]$_.id -eq $promptId }).Count } else { -1 }
      if ($pc -ne 0) { $left++ }
    }
    if ($annId) {
      $alk = Get-W ("/ragdocs/annotations?keyword=" + $stamp + "&page=1&pageSize=50") $H
      $ac = if ([int]$alk.StatusCode -eq 200) { @((($alk.Content | ConvertFrom-Json).data.list)).Count } else { -1 }
      if ($ac -ne 0) { $left++ }
    }
    if ($left -eq 0) { Ok "cleanup (0 leftover)" } else { Bad "cleanup" ("仍有 " + $left + " 项残留") }
  } catch { Bad "cleanup" $_.Exception.Message }
}

Write-Host ("`n== contract-chat: PASS=" + $script:okN + " FAIL=" + $script:badN + " SKIP=" + $script:skipN + " ==")
if ($script:badN -gt 0) { exit 1 }
