# contract-acl.ps1 —— 知识库 ACL 跨用户端到端契约（ragkb 成员可见性裁剪 + 超管豁免 + 权限门槛）。
#
# 真实后端 + 真实 MySQL。新建一个「非超管 / dataScope=self / 仅授予 ragkb:list」的探针用户，
# 用它对 biz_rag_kb_member 的可见性裁剪做端到端断言：
#   ① 库无任何成员记录 -> 探针可见（仅当租户内成员总数为 0 时严格断言）；
#   ② 库配置「他人」成员后 -> 探针立即不可见（列表不含 + 详情 404），超管仍可见（ACL 不裁剪超管）；
#   ③ 直接授权探针用户 -> 可见；改成员角色不影响可见性；撤销 -> 不可见；
#   ④ 以「探针的角色」授权 -> 可见（角色授权路径）；
#   ⑤ 清空全部成员 -> 回到 ① 的开放态（仅当租户内成员总数为 0 时严格断言）；
#   ⑥ 探针缺 ragkb:edit -> 建库 403；匿名 -> 401。
# finally 清理全部成员 / 库 / 用户 / 角色并复查 0 残留（成员行务必删净，否则会污染后续运行的「全开放」基线）。
#
# 前置：① nexadmin-server 在 -BaseUrl（本机建议 18080）；② 本机 MySQL 已配好；③ 默认超级管理员可登录。
# 用法：$env:NEXADMIN_SERVER_PORT='18080'; <起服务>; pwsh -File internal/deploy/rag/tools/contract-acl.ps1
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

$stamp     = Get-Date -Format "MMddHHmmss"
$probeName = "aclprobe" + $stamp
$probePass = "Probe@12345"
$kbName    = "acl-probe-" + $stamp
$roleIds   = New-Object System.Collections.ArrayList
$userIds   = New-Object System.Collections.ArrayList
$memberIds = New-Object System.Collections.ArrayList
$probeId = $null; $roleId = $null; $kbId = $null
$H = $null; $PH = $null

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

# 在菜单树里按权限码找节点 id。
function Find-MenuId($nodes, $perm){
  foreach ($n in @($nodes)) {
    if ($n.perm -eq $perm) { return [string]$n.id }
    if ($n.children) { $r = Find-MenuId $n.children $perm; if ($r) { return $r } }
  }
  return $null
}

# 探针视角：详情状态码 + 列表（按库名过滤）是否命中。
function Probe-View($kid){
  $detail = [int](Get-W ("/ragkbs/" + $kid) $PH).StatusCode
  $lw = Get-W ("/ragkbs?keyword=" + $kbName + "&page=1&pageSize=50") $PH
  $listed = 0
  if ([int]$lw.StatusCode -eq 200) {
    $arr = ($lw.Content | ConvertFrom-Json).data.list
    $listed = @($arr | Where-Object { [string]$_.id -eq [string]$kid }).Count
  }
  return @{ detail = $detail; listed = [int]$listed }
}

try {
  # ---- 登录超管 ----
  $loginBody = @{ type="password"; username=$User; password=$Pass } | ConvertTo-Json -Compress
  $login = Invoke-RestMethod -Uri "$Api/auth/login" -Method Post -Body $loginBody -ContentType "application/json"
  if ($login.code -ne 0 -or -not $login.data.accessToken) { throw ("登录失败: " + ($login | ConvertTo-Json -Compress)) }
  $H = @{ Authorization = "Bearer " + $login.data.accessToken }
  Ok "login (超管)"

  # ---- 存量成员总数（ACL 是租户级开关，决定「全开放」断言能否严格判定）----
  Write-Host "[1] 统计存量成员" -ForegroundColor Cyan
  $preTotal = 0
  $kbCount = 0
  $kbs = Get-W "/ragkbs?page=1&pageSize=500" $H
  if ([int]$kbs.StatusCode -eq 200) {
    $karr = ($kbs.Content | ConvertFrom-Json).data.list
    $kbCount = @($karr).Count
    foreach ($k in @($karr)) {
      $mw = Get-W ("/ragkbs/" + $k.id + "/members") $H
      if ([int]$mw.StatusCode -eq 200) { $preTotal += @(($mw.Content | ConvertFrom-Json).data).Count }
    }
  }
  Note ("存量知识库 " + $kbCount + " 个，存量成员 " + $preTotal + " 条")
  if ($preTotal -eq 0) { Ok "基线：租户内暂无成员记录（可严格断言『全开放』）" }
  else { Skip "基线非空：跳过依赖『租户内成员总数为 0』的严格断言" }

  # ---- 构造探针身份 ----
  Write-Host "[2] 构造探针身份（非超管 + 仅 ragkb:list）" -ForegroundColor Cyan
  $tw = Get-W "/menus/tree" $H
  if ([int]$tw.StatusCode -ne 200) { throw ("读菜单树失败 status=" + $tw.StatusCode) }
  $tree = ($tw.Content | ConvertFrom-Json).data
  $menuId = Find-MenuId $tree "ragkb:list"
  if (-not $menuId) { throw "未找到权限码 ragkb:list 对应的菜单" }
  Ok ("定位菜单 ragkb:list (id=" + $menuId + ")")

  # 选一个探针不持有的既有角色，作为「他人」主体
  $otherRole = $null
  $rw = Get-W "/roles?page=1&pageSize=1000" $H
  if ([int]$rw.StatusCode -eq 200) {
    $otherRole = @(($rw.Content | ConvertFrom-Json).data.list | Where-Object { $_.status -eq "1" })[0]
  }
  if (-not $otherRole) { throw "未找到可用的既有角色" }
  Note ("『他人』角色 = " + $otherRole.name + " (id=" + $otherRole.id + ")")

  # 探针角色：dataScope=self（不裁剪成 all），仅授予 ragkb:list
  $role = Post-J "/roles" @{ name=($kbName + "-role"); code=("aclprobe" + $stamp); sort=990; status="1"; dataScope="self"; remark="ACL 契约探针角色" } $H
  if ($role.code -ne 0) { throw ("建探针角色失败: " + $role.message) }
  $roleId = [string]$role.data.id
  [void]$roleIds.Add($roleId)
  Ok ("建探针角色 (id=" + $roleId + ", dataScope=self)")
  $am = Put-J ("/roles/" + $roleId + "/menus") @{ menuIds=@($menuId) } $H
  if ($am.code -eq 0) { Ok "探针角色仅授予 ragkb:list 菜单" } else { throw ("分配菜单失败: " + $am.message) }

  # 探针用户（默认无密码，随后重置）
  $u = Post-J "/users" @{ username=$probeName; nickname="ACL 探针"; status="1"; gender="0"; roleIds=@($roleId); remark="ACL 契约探针用户" } $H
  if ($u.code -ne 0) { throw ("建探针用户失败: " + $u.message) }
  $probeId = [string]$u.data.id
  [void]$userIds.Add($probeId)
  Ok ("建探针用户 (id=" + $probeId + ", username=" + $probeName + ")")
  $rp = Post-J ("/users/" + $probeId + "/reset-password") @{ password=$probePass } $H
  if ($rp.code -eq 0) { Ok "重置探针密码" } else { throw ("重置密码失败: " + $rp.message) }

  # 探针登录：证明 role -> menu -> perm 生效
  $plBody = @{ type="password"; username=$probeName; password=$probePass } | ConvertTo-Json -Compress
  $pl = Invoke-RestMethod -Uri "$Api/auth/login" -Method Post -Body $plBody -ContentType "application/json"
  if ($pl.code -ne 0 -or -not $pl.data.accessToken) { throw ("探针登录失败: " + ($pl | ConvertTo-Json -Compress)) }
  $PH = @{ Authorization = "Bearer " + $pl.data.accessToken }
  Ok "login (探针用户)"
  $probeList = [int](Get-W "/ragkbs?page=1&pageSize=1" $PH).StatusCode
  if ($probeList -eq 200) { Ok "探针可访问 /ragkbs（ragkb:list 生效）" } else { Bad "探针访问 /ragkbs" ("status=" + $probeList) }

  # ---- 建库 + 可见性裁剪 ----
  Write-Host "[3] 建库 + 可见性裁剪" -ForegroundColor Cyan
  $kb = Post-J "/ragkbs" @{ name=$kbName; description="ACL 契约知识库" } $H
  if ($kb.code -ne 0) { throw ("建库失败: " + $kb.message) }
  $kbId = [string]$kb.data.id
  Ok ("建知识库 (id=" + $kbId + ")")

  # ① 无成员 -> 探针可见
  $v = Probe-View $kbId
  if ($preTotal -eq 0) {
    if ($v.detail -eq 200 -and $v.listed -ge 1) { Ok ("无成员记录 -> 探针可见 (detail=200, listed=" + $v.listed + ")") }
    else { Bad "无成员记录 -> 探针可见" ("detail=" + $v.detail + " listed=" + $v.listed) }
  } else { Note ("无成员记录 -> 探针可见：跳过（基线非空, detail=" + $v.detail + " listed=" + $v.listed + "）") }

  # ② 加「他人」成员 -> 探针不可见，超管仍可见
  $m1 = Post-J ("/ragkbs/" + $kbId + "/members") @{ subjectType="role"; subjectId=[string]$otherRole.id; role="owner" } $H
  if ($m1.code -ne 0) { throw ("加『他人』成员失败: " + $m1.message) }
  [void]$memberIds.Add([string]$m1.data.id)
  Ok ("库配置『他人』成员（角色 " + $otherRole.name + "）")
  $v = Probe-View $kbId
  if ($v.detail -eq 404 -and $v.listed -eq 0) { Ok "配置他人成员 -> 探针不可见 (detail=404, listed=0)" }
  else { Bad "配置他人成员 -> 探针不可见" ("detail=" + $v.detail + " listed=" + $v.listed) }
  $adminDetail = [int](Get-W ("/ragkbs/" + $kbId) $H).StatusCode
  if ($adminDetail -eq 200) { Ok "超管始终可见（ACL 不裁剪超管, detail=200）" } else { Bad "超管始终可见" ("detail=" + $adminDetail) }

  # ③ 直接授权探针用户 -> 可见
  $m2 = Post-J ("/ragkbs/" + $kbId + "/members") @{ subjectType="user"; subjectId=$probeId; role="viewer" } $H
  if ($m2.code -ne 0) { throw ("加探针成员失败: " + $m2.message) }
  $m2id = [string]$m2.data.id
  [void]$memberIds.Add($m2id)
  $v = Probe-View $kbId
  if ($v.detail -eq 200 -and $v.listed -ge 1) { Ok "直接授权探针用户 -> 可见" } else { Bad "直接授权探针用户 -> 可见" ("detail=" + $v.detail + " listed=" + $v.listed) }

  # 改成员角色 editor -> 仍可见
  $up = Put-J ("/ragkbs/" + $kbId + "/members/" + $m2id) @{ role="editor" } $H
  if ($up.code -eq 0 -and $up.data.role -eq "editor") { Ok "改成员角色 viewer -> editor" } else { Bad "改成员角色" ("code=" + $up.code + " role=" + $up.data.role) }
  $v = Probe-View $kbId
  if ($v.detail -eq 200) { Ok "改成员角色后仍可见 (detail=200)" } else { Bad "改成员角色后仍可见" ("detail=" + $v.detail) }

  # 撤销直接授权 -> 不可见
  $d = Del-W ("/ragkbs/" + $kbId + "/members/" + $m2id) $H
  if ([int]$d.StatusCode -eq 200) { Ok "撤销探针直接授权 (200)" } else { Bad "撤销探针直接授权" ("status=" + $d.StatusCode) }
  $v = Probe-View $kbId
  if ($v.detail -eq 404 -and $v.listed -eq 0) { Ok "撤销直接授权 -> 探针不可见" } else { Bad "撤销直接授权 -> 探针不可见" ("detail=" + $v.detail + " listed=" + $v.listed) }

  # ④ 以探针的角色授权 -> 可见（角色授权路径）
  $m3 = Post-J ("/ragkbs/" + $kbId + "/members") @{ subjectType="role"; subjectId=$roleId; role="viewer" } $H
  if ($m3.code -ne 0) { throw ("角色授权失败: " + $m3.message) }
  $m3id = [string]$m3.data.id
  [void]$memberIds.Add($m3id)
  $v = Probe-View $kbId
  if ($v.detail -eq 200 -and $v.listed -ge 1) { Ok "以探针角色授权 -> 可见（角色授权路径生效）" } else { Bad "以探针角色授权 -> 可见" ("detail=" + $v.detail + " listed=" + $v.listed) }

  # ⑤ 清空全部成员 -> 回到开放态
  Del-W ("/ragkbs/" + $kbId + "/members/" + $m3id) $H | Out-Null
  Del-W ("/ragkbs/" + $kbId + "/members/" + [string]$m1.data.id) $H | Out-Null
  $mw2 = Get-W ("/ragkbs/" + $kbId + "/members") $H
  $remaining = if ([int]$mw2.StatusCode -eq 200) { @(($mw2.Content | ConvertFrom-Json).data).Count } else { -1 }
  if ($remaining -eq 0) { Ok "清空库成员（0 条）" } else { Bad "清空库成员" ("remaining=" + $remaining) }
  $v = Probe-View $kbId
  if ($preTotal -eq 0) {
    if ($v.detail -eq 200 -and $v.listed -ge 1) { Ok "清空成员 -> 回到开放态（探针可见）" } else { Bad "清空成员 -> 开放态" ("detail=" + $v.detail + " listed=" + $v.listed) }
  } else { Note ("清空成员 -> 开放态：跳过（基线非空, detail=" + $v.detail + " listed=" + $v.listed + "）") }

  # ⑥ 权限门槛
  $neg = Post-W "/ragkbs" @{ name=("acl-deny-" + $stamp) } $PH
  if ([int]$neg.StatusCode -eq 403) { Ok "探针缺 ragkb:edit -> 建库 403" } else { Bad "探针建库应 403" ("status=" + $neg.StatusCode) }
  $anon = Invoke-WebRequest -Uri "$Api/ragkbs" -SkipHttpErrorCheck -TimeoutSec 30
  if ([int]$anon.StatusCode -eq 401) { Ok "匿名访问 /ragkbs -> 401" } else { Bad "匿名访问应 401" ("status=" + $anon.StatusCode) }
}
catch { Bad "fatal" $_.Exception.Message }
finally {
  Write-Host "[4] 清理与复查" -ForegroundColor Cyan
  try {
    if ($kbId) {
      # 先删成员：删库不会级联删成员行（表无外键 / 无钩子），残留会污染后续运行的「全开放」基线
      foreach ($mid in $memberIds) { try { Del-W ("/ragkbs/" + $kbId + "/members/" + $mid) $H | Out-Null } catch {} }
      try {
        $mw = Get-W ("/ragkbs/" + $kbId + "/members") $H
        if ([int]$mw.StatusCode -eq 200) {
          foreach ($mm in @(($mw.Content | ConvertFrom-Json).data)) { Del-W ("/ragkbs/" + $kbId + "/members/" + $mm.id) $H | Out-Null }
        }
      } catch {}
      Del-W ("/ragkbs/" + $kbId) $H | Out-Null
    }
    foreach ($id in $userIds) { try { Del-W ("/users/" + $id) $H | Out-Null } catch {} }
    foreach ($id in $roleIds) { try { Del-W ("/roles/" + $id) $H | Out-Null } catch {} }

    $left = 0
    if ($kbId)    { if ([int](Get-W ("/ragkbs/" + $kbId) $H).StatusCode -ne 404) { $left++ } }
    if ($probeId) { if ([int](Get-W ("/users/" + $probeId) $H).StatusCode -ne 404) { $left++ } }
    if ($roleId)  { if ([int](Get-W ("/roles/" + $roleId) $H).StatusCode -ne 404) { $left++ } }
    if ($left -eq 0) { Ok "cleanup (0 leftover)" } else { Bad "cleanup" ("仍有 " + $left + " 项残留") }
  } catch { Bad "cleanup" $_.Exception.Message }
}

Write-Host ("`n== contract-acl: PASS=" + $script:okN + " FAIL=" + $script:badN + " SKIP=" + $script:skipN + " ==")
if ($script:badN -gt 0) { exit 1 }