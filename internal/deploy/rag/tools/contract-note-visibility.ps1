# contract-note-visibility.ps1 —— 内部备注可见性 + @ 补全候选 端到端契约（真实后端 + 真实 MySQL）。
#
# 覆盖：
#   ① 团队备注所有人可见；私密备注只有作者本人可见（作者回读能看到）；
#   ② 私密备注里的 @ 不触发通知（mentions=0）；
#   ③ 备注只有作者能删：删别人的（含私密）一律 404，不暴露存在性；
#   ④ 「能看工单的人」以此为准做可见性断言（探针：非超管 + 仅授予 ragchat:list/edit）；
#   ⑤ mention-candidates 只回 username/nickname（无手机号/邮箱），排除自己，支持按昵称匹配；
# finally 清理会话/工单/备注/探针用户与角色并复查 0 残留。
#
# 前置：① nexadmin-server 在 -BaseUrl（本机建议 18080）；② 本机 MySQL；③ 默认超管可登录。
# 用法：pwsh -File internal/deploy/rag/tools/contract-note-visibility.ps1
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
$probeName = "nvprobe" + $stamp
$probeNick = "备注探针" + $stamp
$probePass = "Probe@12345"
$convId = $null; $ticketId = $null; $probeId = $null; $roleId = $null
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
function Put-J($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-RestMethod -Uri ("$Api$u") -Method Put -Headers $h -Body $b -ContentType "application/json"
}
function Del-W($u, $h){ Invoke-WebRequest -Uri ("$Api$u") -Method Delete -Headers $h -SkipHttpErrorCheck -TimeoutSec 60 }

function Find-MenuId($nodes, $perm){
  foreach ($n in @($nodes)) {
    if ($n.perm -eq $perm) { return [string]$n.id }
    if ($n.children) { $r = Find-MenuId $n.children $perm; if ($r) { return $r } }
  }
  return $null
}
function Notes($h){
  $w = Get-W ("/ragchats/tickets/" + $ticketId + "/notes") $h
  if ([int]$w.StatusCode -ne 200) { return @() }
  return @(($w.Content | ConvertFrom-Json).data)
}

try {
  # ---- [1] 超管 + 探针身份（非超管，仅 ragchat:list / ragchat:edit）----
  $login = Post-J "/auth/login" @{ type="password"; username=$User; password=$Pass } $null
  if ($login.code -ne 0 -or -not $login.data.accessToken) { throw ("登录失败: " + ($login | ConvertTo-Json -Compress)) }
  $H = @{ Authorization = "Bearer " + $login.data.accessToken }
  Ok "login (超管)"

  $tw = Get-W "/menus/tree" $H
  if ([int]$tw.StatusCode -ne 200) { throw ("读菜单树失败 status=" + $tw.StatusCode) }
  $tree = ($tw.Content | ConvertFrom-Json).data
  $menuList = Find-MenuId $tree "ragchat:list"
  $menuEdit = Find-MenuId $tree "ragchat:edit"
  if (-not $menuList -or -not $menuEdit) { throw "未找到 ragchat:list / ragchat:edit 菜单" }

  $role = Post-J "/roles" @{ name=("nvprobe-" + $stamp); code=("nvprobe" + $stamp); sort=991; status="1"; dataScope="self"; remark="备注可见性契约探针角色" } $H
  if ($role.code -ne 0) { throw ("建探针角色失败: " + $role.message) }
  $roleId = [string]$role.data.id
  $am = Put-J ("/roles/" + $roleId + "/menus") @{ menuIds=@($menuList, $menuEdit) } $H
  if ($am.code -ne 0) { throw ("分配菜单失败: " + $am.message) }
  $u = Post-J "/users" @{ username=$probeName; nickname=$probeNick; status="1"; gender="0"; roleIds=@($roleId); remark="备注可见性契约探针" } $H
  if ($u.code -ne 0) { throw ("建探针用户失败: " + $u.message) }
  $probeId = [string]$u.data.id
  $rp = Post-J ("/users/" + $probeId + "/reset-password") @{ password=$probePass } $H
  if ($rp.code -ne 0) { throw ("重置密码失败: " + $rp.message) }
  $pl = Post-J "/auth/login" @{ type="password"; username=$probeName; password=$probePass } $null
  if ($pl.code -ne 0 -or -not $pl.data.accessToken) { throw ("探针登录失败: " + ($pl | ConvertTo-Json -Compress)) }
  $PH = @{ Authorization = "Bearer " + $pl.data.accessToken }
  Ok ("建探针身份 (role=" + $roleId + ", user=" + $probeName + "，仅 ragchat:list/edit)")

  # ---- [2] 工单 + 两类备注 ----
  Write-Host "`n[2] 团队备注 vs 私密备注" -ForegroundColor Cyan
  $conv = Post-J "/ragchats/conversations" @{ title=("E2E 备注可见性 " + $stamp); kbIds=@() } $H
  $convId = [string]$conv.data.id
  $tk = Post-J ("/ragchats/conversations/" + $convId + "/ticket") @{ question=("备注可见性 " + $stamp) } $H
  $ticketId = [string]$tk.data.id
  Ok ("建工单 (id=" + $ticketId + ")")

  $n1 = Post-J ("/ragchats/tickets/" + $ticketId + "/notes") @{ content=("团队备注 " + $stamp) } $H
  if ($n1.code -eq 0 -and $n1.data.visibility -eq "team") { Ok "默认新建的是团队备注" } else { Bad "默认可见性" ("visibility=" + $n1.data.visibility) }
  $n2 = Post-J ("/ragchats/tickets/" + $ticketId + "/notes") @{ content=("私密备注 @" + $probeName + " " + $stamp); visibility="private" } $H
  if ($n2.code -eq 0 -and $n2.data.visibility -eq "private") { Ok "可新建私密备注" } else { Bad "私密备注创建" (($n2 | ConvertTo-Json -Compress)) }
  if ([int]$n2.data.mentions -eq 0) { Ok "私密备注里的 @ 不触发通知（mentions=0）" } else { Bad "私密备注不应通知他人" ("mentions=" + $n2.data.mentions) }
  $n1Id = [string]$n1.data.id; $n2Id = [string]$n2.data.id

  # ---- [3] 可见性：作者看得全，别人看不到私密 ----
  Write-Host "`n[3] 可见性与删除权限" -ForegroundColor Cyan
  $adminNotes = Notes $H
  if ($adminNotes.Count -eq 2) { Ok "作者能看到 2 条（团队 + 私密）" } else { Bad "作者可见条数" ("count=" + $adminNotes.Count) }
  $probeNotes = Notes $PH
  if ($probeNotes.Count -eq 1 -and $probeNotes[0].id -eq $n1Id) { Ok "他人只看得到团队备注" } else { Bad "他人可见性" (($probeNotes | ConvertTo-Json -Compress).Substring(0, [Math]::Min(200, ($probeNotes | ConvertTo-Json -Compress).Length))) }

  $delOther = Del-W ("/ragchats/tickets/" + $ticketId + "/notes/" + $n2Id) $PH
  if ([int]$delOther.StatusCode -eq 404) { Ok "删别人的私密备注 -> 404（不暴露存在性）" } else { Bad "删他人私密备注应 404" ("status=" + $delOther.StatusCode) }
  $delTeam = Del-W ("/ragchats/tickets/" + $ticketId + "/notes/" + $n1Id) $PH
  if ([int]$delTeam.StatusCode -eq 404) { Ok "删别人的团队备注 -> 404" } else { Bad "删他人团队备注应 404" ("status=" + $delTeam.StatusCode) }

  # 探针写自己的私密备注：作者可见、超管看不到（私密是「仅作者」，不是「仅管理员」）
  $n3 = Post-J ("/ragchats/tickets/" + $ticketId + "/notes") @{ content=("探针私密 " + $stamp); visibility="private" } $PH
  $n3Id = [string]$n3.data.id
  $probeAfter = Notes $PH
  $adminAfter = Notes $H
  if (@($probeAfter | Where-Object { $_.id -eq $n3Id }).Count -eq 1) { Ok "作者能读到自己的私密备注" } else { Bad "作者读自己私密备注" ("count=" + $probeAfter.Count) }
  if (@($adminAfter | Where-Object { $_.id -eq $n3Id }).Count -eq 0) { Ok "他人的私密备注对超管也不可见" } else { Bad "超管不应看到他人私密备注" }

  # ---- [4] @ 补全候选 ----
  Write-Host "`n[4] @ 补全候选" -ForegroundColor Cyan
  $byName = (Get-J ("/ragchats/mention-candidates?keyword=" + $probeName + "&limit=8") $H).data
  if (@($byName).Count -eq 1 -and $byName[0].username -eq $probeName) { Ok "按用户名命中探针" } else { Bad "按用户名命中" (($byName | ConvertTo-Json -Compress).Substring(0, [Math]::Min(160, ($byName | ConvertTo-Json -Compress).Length))) }
  if (@($byName).Count -ge 1 -and -not ($byName[0].PSObject.Properties.Name -contains "phone") -and -not ($byName[0].PSObject.Properties.Name -contains "email")) { Ok "候选只回 username/nickname（无手机号/邮箱）" } else { Bad "候选字段多余" (($byName[0].PSObject.Properties.Name) -join ",") }
  $byNick = (Get-J ("/ragchats/mention-candidates?keyword=" + [uri]::EscapeDataString($probeNick) + "&limit=8") $H).data
  if (@($byNick | Where-Object { $_.username -eq $probeName }).Count -eq 1) { Ok "按昵称也能命中" } else { Bad "按昵称匹配" (($byNick | ConvertTo-Json -Compress).Substring(0, [Math]::Min(160, ($byNick | ConvertTo-Json -Compress).Length))) }
  $self = (Get-J "/ragchats/mention-candidates?keyword=admin&limit=8" $H).data
  if (@($self | Where-Object { $_.username -eq "admin" }).Count -eq 0) { Ok "候选排除发起人自己" } else { Bad "候选不应包含自己" }
  $cap = (Get-J "/ragchats/mention-candidates?limit=50" $H).data
  if (@($cap).Count -le 20) { Ok "候选上限被钳到 20 以内" } else { Bad "候选上限" ("count=" + @($cap).Count) }

  # 作者删自己的备注可以；删完再删 404
  $delOwn = Del-W ("/ragchats/tickets/" + $ticketId + "/notes/" + $n1Id) $H
  $delAgain = Del-W ("/ragchats/tickets/" + $ticketId + "/notes/" + $n1Id) $H
  if ([int]$delOwn.StatusCode -eq 200 -and [int]$delAgain.StatusCode -eq 404) { Ok "作者删自己的备注成功，重复删 404" } else { Bad "作者删除" ("first=" + $delOwn.StatusCode + " again=" + $delAgain.StatusCode) }
}
catch { Bad "fatal" $_.Exception.Message }
finally {
  Write-Host "`n[5] 清理与复查" -ForegroundColor Cyan
  try {
    if ($convId) { try { Del-W ("/ragchats/conversations/" + $convId) $H | Out-Null } catch {} }
    if ($probeId) { try { Del-W ("/users/" + $probeId) $H | Out-Null } catch {} }
    if ($roleId) { try { Del-W ("/roles/" + $roleId) $H | Out-Null } catch {} }
    $leftNotes = Notes $H
    $g = if ($probeId) { [int](Get-W ("/users/" + $probeId) $H).StatusCode } else { 404 }
    if ($leftNotes.Count -eq 0 -and $g -eq 404) { Ok "cleanup (备注 0 条、探针 404)" } else { Bad "cleanup" ("notes=" + $leftNotes.Count + " user=" + $g) }
    Note "备注随工单/会话一并删除（§69.31 的级联），角色与用户也已移除"
  } catch { Bad "cleanup" $_.Exception.Message }
}

Write-Host ("`n== contract-note-visibility: PASS=" + $script:okN + " FAIL=" + $script:badN + " ==")
if ($script:badN -gt 0) { exit 1 }
