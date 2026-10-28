# contract-mention.ps1 —— 备注 @ 提及 → 框架站内消息中心 端到端契约（真实后端 + 真实 MySQL）。
#
# 覆盖 ragchat + internal/ragmention：
#   ① 坐席备注 @用户名/@昵称 -> 收件人在 GET /messages 里看得到（分类 business、link /ragchat）；
#   ② 自己 @ 自己不通知；重复 @ 去重；未命中用户名与邮箱不算提及；
#   ③ 顶栏铃铛口径 GET /messages/unread-count 随之增加；PUT /messages/:id/read、read-all、DELETE 生效；
#   ④ 越权：他人（含超管）拿消息 id 标记已读 -> 404；超管删除他人消息不会真的删掉；
#   ⑤ 删除会话级联清理工单与内部备注（不留孤儿行）。
# finally 探针删掉自己的消息、删除会话与探针用户并复查。
#
# 前置：① nexadmin-server 在 -BaseUrl（本机建议 18080）；② 本机 MySQL 已配好；③ 默认超级管理员可登录。
# 用法：pwsh -File internal/deploy/rag/tools/contract-mention.ps1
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

$stamp     = Get-Date -Format "MMddHHmmss"
$probeName = "mtp" + $stamp          # 用户名只用字母数字，方便 @ 解析
$probeNick = "提及探针" + $stamp
$probePass = "Probe@12345"
$question  = "E2E-mention-" + $stamp + " 订单为什么还没发货"
$convId = $null; $ticketId = $null; $probeId = $null; $msgIds = @()
$H = $null; $PH = $null

function Get-J($u, $h){ Invoke-RestMethod -Uri ("$Api$u") -Method Get -Headers $h }
function Get-W($u, $h){ Invoke-WebRequest -Uri ("$Api$u") -Method Get -Headers $h -SkipHttpErrorCheck -TimeoutSec 60 }
function Post-J($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-RestMethod -Uri ("$Api$u") -Method Post -Headers $h -Body $b -ContentType "application/json"
}
function Post-W($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-WebRequest -Uri ("$Api$u") -Method Post -Headers $h -Body $b -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 60
}
function Put-W($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-WebRequest -Uri ("$Api$u") -Method Put -Headers $h -Body $b -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 60
}
function Del-W($u, $h){ Invoke-WebRequest -Uri ("$Api$u") -Method Delete -Headers $h -SkipHttpErrorCheck -TimeoutSec 60 }

# 探针消息箱里本次运行的消息（按标题=工单问题过滤，天然与历史/演示数据隔离）
function Msg-For($h){
  $w = Get-W ("/messages?keyword=" + [uri]::EscapeDataString($question) + "&page=1&pageSize=50") $h
  if ([int]$w.StatusCode -ne 200) { return $null }
  $d = ($w.Content | ConvertFrom-Json).data
  return @($d.list)
}
function Unread-Msg($h){ [int](Get-J "/messages/unread-count" $h).data.messages }

try {
  # ---- [1] 超管登录 + 探针身份 ----
  $login = Post-J "/auth/login" @{ type="password"; username=$User; password=$Pass } $null
  if ($login.code -ne 0 -or -not $login.data.accessToken) { throw ("登录失败: " + ($login | ConvertTo-Json -Compress)) }
  $H = @{ Authorization = "Bearer " + $login.data.accessToken }
  Ok "login (超管)"

  $roleId = $null
  $rw = Get-W "/roles?page=1&pageSize=200" $H
  if ([int]$rw.StatusCode -eq 200) {
    $first = @(($rw.Content | ConvertFrom-Json).data.list | Where-Object { $_.status -eq "1" })[0]
    if ($first) { $roleId = [string]$first.id }
  }
  if (-not $roleId) { throw "未找到可分配的既有角色" }

  $u = Post-J "/users" @{ username=$probeName; nickname=$probeNick; status="1"; gender="0"; roleIds=@($roleId); remark="mention 契约探针" } $H
  if ($u.code -ne 0) { throw ("建探针用户失败: " + $u.message) }
  $probeId = [string]$u.data.id
  Ok ("建探针用户 (username=" + $probeName + ", 昵称=" + $probeNick + ")")
  $rp = Post-J ("/users/" + $probeId + "/reset-password") @{ password=$probePass } $H
  if ($rp.code -ne 0) { throw ("重置密码失败: " + $rp.message) }

  $pl = Post-J "/auth/login" @{ type="password"; username=$probeName; password=$probePass } $null
  if ($pl.code -ne 0 -or -not $pl.data.accessToken) { throw ("探针登录失败: " + ($pl | ConvertTo-Json -Compress)) }
  $PH = @{ Authorization = "Bearer " + $pl.data.accessToken }
  Ok "login (探针用户)"

  $baseProbe = @(Msg-For $PH).Count
  if ($null -eq $baseProbe -or $baseProbe -eq 0) { Ok "基线：探针本次运行 0 条消息" } else { Bad "探针基线应为 0" ("count=" + $baseProbe) }

  # ---- [2] 备注 @ 提及 ----
  Write-Host "`n[2] 备注 @ 提及 -> 站内消息" -ForegroundColor Cyan
  $conv = Post-J "/ragchats/conversations" @{ title=("E2E 提及 " + $stamp); kbIds=@() } $H
  if ($conv.code -ne 0) { throw ("建会话失败: " + $conv.message) }
  $convId = [string]$conv.data.id
  $tk = Post-J ("/ragchats/conversations/" + $convId + "/ticket") @{ question=$question; note="催办" } $H
  if ($tk.code -ne 0) { throw ("建工单失败: " + $tk.message) }
  $ticketId = [string]$tk.data.id
  Ok ("建工单 (id=" + $ticketId + ")")

  $noteU = "@" + $probeName + " 这单需要你确认仓库库存，谢谢。"
  $n1 = Post-J ("/ragchats/tickets/" + $ticketId + "/notes") @{ content=$noteU } $H
  if ($n1.code -ne 0) { throw ("加备注失败: " + $n1.message) }
  if ([int]$n1.data.mentions -eq 1) { Ok "备注 @用户名 -> mentions=1" } else { Bad "mentions 应为 1" ("mentions=" + $n1.data.mentions) }

  $noteN = "@" + $probeNick + " 请看这条。"
  $n2 = Post-J ("/ragchats/tickets/" + $ticketId + "/notes") @{ content=$noteN } $H
  if ([int]$n2.data.mentions -eq 1) { Ok "备注 @昵称 -> mentions=1" } else { Bad "昵称提及 mentions 应为 1" ("mentions=" + $n2.data.mentions) }

  $n3 = Post-J ("/ragchats/tickets/" + $ticketId + "/notes") @{ content=("@" + $User + " 和 @" + $probeName + " 一起跟进") } $H
  if ([int]$n3.data.mentions -eq 1) { Ok "自己 @ 自己不通知（混合提及 mentions=1）" } else { Bad "混合提及 mentions 应为 1" ("mentions=" + $n3.data.mentions) }

  $n4 = Post-J ("/ragchats/tickets/" + $ticketId + "/notes") @{ content=("请联系 nobody" + $stamp + " 处理，邮箱 admin@example.com") } $H
  if ([int]$n4.data.mentions -eq 0) { Ok "未命中用户名与邮箱不算提及（mentions=0）" } else { Bad "mentions 应为 0" ("mentions=" + $n4.data.mentions) }

  $n5 = Post-J ("/ragchats/tickets/" + $ticketId + "/notes") @{ content=("@" + $probeName + " 先看，@" + $probeName + " 麻烦回一下") } $H
  if ([int]$n5.data.mentions -eq 1) { Ok "重复 @ 去重（mentions=1）" } else { Bad "重复 @ 应去重" ("mentions=" + $n5.data.mentions) }

  # ---- [3] 收件人视角（框架消息中心）----
  Write-Host "`n[3] 探针消息中心" -ForegroundColor Cyan
  $msgs = Msg-For $PH
  if ($null -eq $msgs) { throw "探针读取 /messages 失败" }
  if (@($msgs).Count -eq 4) { Ok "探针收到 4 条提及消息（5 次备注里 4 次命中）" } else { Bad "消息条数应为 4" ("count=" + @($msgs).Count) }
  $m0 = @($msgs)[0]
  if ($m0.category -eq "business") { Ok "消息分类 = business（框架消息中心既有分类）" } else { Bad "分类错误" ("category=" + $m0.category) }
  if ($m0.title -eq $question) { Ok "消息标题 = 工单问题" } else { Bad "标题错误" ("title=" + $m0.title) }
  if ($m0.content -like "*$probeName*") { Ok "消息正文含备注原文" } else { Bad "正文缺少备注" ("content=" + $m0.content) }
  if ($m0.link -eq "/ragchat") { Ok "消息 link = /ragchat" } else { Bad "link 错误" ("link=" + $m0.link) }
  if (-not $m0.readAt) { Ok "新消息未读" } else { Bad "新消息应未读" }
  if (Unread-Msg $PH -ge 4) { Ok "铃铛口径 unread-count >= 4" } else { Bad "未读数不符" ("messages=" + (Unread-Msg $PH)) }

  $msgIds = @($msgs | ForEach-Object { [string]$_.id })
  $one = $msgIds[0]
  $mr = Put-W ("/messages/" + $one + "/read") $null $PH
  if ([int]$mr.StatusCode -eq 200) { Ok "PUT /messages/:id/read 200" } else { Bad "标记已读失败" ("status=" + $mr.StatusCode) }
  $after = @(Msg-For $PH | Where-Object { $_.id -eq $one })
  if (@($after).Count -eq 1 -and $after[0].readAt) { Ok "回读该条已带 readAt" } else { Bad "已读状态未回读" }
  $unReadOnly = Get-W ("/messages?unread=1&keyword=" + [uri]::EscapeDataString($question) + "&page=1&pageSize=50") $PH
  $stillUnread = @((($unReadOnly.Content | ConvertFrom-Json).data.list) | Where-Object { $_.id -eq $one }).Count
  if ([int]$unReadOnly.StatusCode -eq 200 -and $stillUnread -eq 0) { Ok "unread=1 过滤生效" } else { Bad "unread=1 过滤" ("status=" + $unReadOnly.StatusCode + " left=" + $stillUnread) }

  # ---- [4] 越权与隔离 ----
  Write-Host "`n[4] 越权与隔离" -ForegroundColor Cyan
  $xread = Put-W ("/messages/" + $one + "/read") $null $H
  if ([int]$xread.StatusCode -eq 404) { Ok "超管标记他人消息已读 -> 404" } else { Bad "越权已读应 404" ("status=" + $xread.StatusCode) }
  $xdel = Del-W ("/messages/" + $one) $H
  $stillThere = @(Msg-For $PH | Where-Object { $_.id -eq $one }).Count
  if ($stillThere -eq 1) { Ok "超管删他人消息未真正删除（无副作用）" } else { Bad "他人消息被删" ("left=" + $stillThere) }
  $adminMsgs = @(Msg-For $H)
  if (@($adminMsgs).Count -eq 0) { Ok "超管消息箱看不到探针的提及消息" } else { Bad "超管箱混入他人消息" ("count=" + @($adminMsgs).Count) }
  $anon = Invoke-WebRequest -Uri "$Api/messages" -SkipHttpErrorCheck -TimeoutSec 30
  if ([int]$anon.StatusCode -eq 401) { Ok "匿名访问 /messages -> 401" } else { Bad "匿名应 401" ("status=" + $anon.StatusCode) }

  # ---- [5] 级联清理：删会话带走工单与备注 ----
  Write-Host "`n[5] 会话删除级联" -ForegroundColor Cyan
  $notesBefore = @((Get-J ("/ragchats/tickets/" + $ticketId + "/notes") $H).data).Count
  if ($notesBefore -ge 5) { Ok ("工单备注 " + $notesBefore + " 条（提及来源）") } else { Bad "备注条数不符" ("count=" + $notesBefore) }
  Del-W ("/ragchats/conversations/" + $convId) $H | Out-Null
  $notesAfterW = Get-W ("/ragchats/tickets/" + $ticketId + "/notes") $H
  $notesLeft = @((($notesAfterW.Content | ConvertFrom-Json).data)).Count
  $tkList = @(Get-W "/ragchats/tickets?keyword=$stamp&page=1&pageSize=100" $H)
  $ticketStill = 0
  if ([int]$tkList[0].StatusCode -eq 200) { $ticketStill = @((($tkList[0].Content | ConvertFrom-Json).data.list) | Where-Object { $_.id -eq $ticketId }).Count }
  if ((([int]$notesAfterW.StatusCode -eq 404) -or ($notesLeft -eq 0)) -and $ticketStill -eq 0) { Ok "删会话级联清掉工单与内部备注" } else { Bad "级联清理" ("notesStatus=" + $notesAfterW.StatusCode + " notes=" + $notesLeft + " ticket=" + $ticketStill) }
  $convId = $null   # 已删除，finally 不必再删
}
catch { Bad "fatal" $_.Exception.Message }
finally {
  Write-Host "`n[6] 清理与复查" -ForegroundColor Cyan
  try {
    foreach ($mid in $msgIds) { try { Del-W ("/messages/" + $mid) $PH | Out-Null } catch {} }
    if ($convId)  { try { Del-W ("/ragchats/conversations/" + $convId) $H | Out-Null } catch {} }
    if ($probeId) { try { Del-W ("/users/" + $probeId) $H | Out-Null } catch {} }
    $left = @(Msg-For $PH).Count
    $g = if ($probeId) { [int](Get-W ("/users/" + $probeId) $H).StatusCode } else { 404 }
    if ($left -eq 0 -and $g -eq 404) { Ok "cleanup (0 leftover：探针消息清空、探针 404)" } else { Bad "cleanup" ("msgs=" + $left + " user=" + $g) }
  } catch { Bad "cleanup" $_.Exception.Message }
}

Write-Host ("`n== contract-mention: PASS=" + $script:okN + " FAIL=" + $script:badN + " ==")
if ($script:badN -gt 0) { exit 1 }
