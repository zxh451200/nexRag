# contract-ops.ps1 —— ragkb 审批流 + ragops 告警规则 控制面端到端契约（真实后端 + 真实 MySQL）。
#
# 覆盖两族此前无契约的控制面端点：
#   (A) ragkb 审批流 /ragkbs/approvals：提交(publish/offline/delete) / 列表(status 过滤) / approve /
#       reject / 已决策再决策 400 / 非法 action 400 / 缺 kbId 400 / 未知 kbId 404 / 未知审批 id 404 / 匿名 401。
#       审批无删除接口 -> 清理用本机 mysql.exe 兜底删 biz_rag_approval（不可用时如实 Note）。
#   (B) ragops 告警规则 /ragops/alert-rules：建/列/改/删(单条 + 批量 ?ids=)/evaluate / 缺 name、metric 400 /
#       未知 id PUT 404 / 未知 id DELETE 200(GORM 删除无行不报错) / 不支持的指标 evaluate 400 / 匿名 401。
#       规则表无 deleted_at（硬删除）；evaluate 命中写 biz_rag_alert_event，由 finally 兜底清理。
# finally 逐个删并复查 0 残留。
#
# 前置：① nexadmin-server 在 -BaseUrl；② 本机 MySQL（phpStudy 127.0.0.1:3306，库 nexrag）；③ 超管可登录。
# 用法：$env:NEXADMIN_SERVER_PORT='18086'; <起服务>; pwsh -File internal/deploy/rag/tools/contract-ops.ps1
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
$kbName    = "ops-approval-kb-" + $stamp
$ruleF     = "ops-alert-fire-" + $stamp
$ruleN     = "ops-alert-noop-" + $stamp
$ruleB     = "ops-alert-bad-" + $stamp
$unknownId = "999999999999999999"

$mysqlExe = if ($env:NEXRAG_MYSQL_EXE) { $env:NEXRAG_MYSQL_EXE }
  elseif (Test-Path 'D:\chengxu\phpstudy_pro\Extensions\MySQL8.0.12\bin\mysql.exe') { 'D:\chengxu\phpstudy_pro\Extensions\MySQL8.0.12\bin\mysql.exe' }
  else { (Get-Command mysql -ErrorAction SilentlyContinue).Source }

$H = $null
$kbId = $null; $apA = $null; $apB = $null
$ruleFireId = $null; $ruleNoopId = $null; $ruleBadId = $null
$allRuleIds = New-Object System.Collections.ArrayList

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
function Put-W($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-WebRequest -Uri ("$Api$u") -Method Put -Headers $h -Body $b -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 60
}
function Del-W($u, $h){ Invoke-WebRequest -Uri ("$Api$u") -Method Delete -Headers $h -SkipHttpErrorCheck -TimeoutSec 60 }
function Anon-W($u){ Invoke-WebRequest -Uri ("$Api$u") -Method Get -SkipHttpErrorCheck -TimeoutSec 60 }

# 命中计数：分页列表里按 id 命中条数；非 200 返回 -1。
function In-List($u, $id, $h){
  $r = Get-W $u $h
  if ([int]$r.StatusCode -ne 200) { return -1 }
  $arr = ($r.Content | ConvertFrom-Json).data.list
  return @($arr | Where-Object { [string]$_.id -eq [string]$id }).Count
}
# 列表总条数（pageSize 已设大）；非 200 返回 -1。
function List-Len($u, $h){
  $r = Get-W $u $h
  if ([int]$r.StatusCode -ne 200) { return -1 }
  return @((($r.Content | ConvertFrom-Json).data.list)).Count
}
# 本机 mysql.exe 兜底（长选项；短选项会被 PowerShell 参数绑定拆坏）。
function Sql-Exe(){
  $exe = $mysqlExe
  if ($exe -and (Test-Path $exe)) { return $exe }
  $cmd = Get-Command mysql -ErrorAction SilentlyContinue
  if ($cmd) { return $cmd.Source }
  return $null
}
function Sql-Scalar($sql){
  $exe = Sql-Exe
  if (-not $exe) { return $null }
  $out = @(& $exe --host=127.0.0.1 --port=3306 --user=root --password=123456 --protocol=tcp nexrag -N -B -e $sql 2>$null)
  if ($LASTEXITCODE -ne 0) { return $null }
  if ($out.Count -eq 0) { return $null }
  return [int]($out[0].ToString().Trim())
}
function Sql-Del($sql){
  $exe = Sql-Exe
  if (-not $exe) { return $false }
  & $exe --host=127.0.0.1 --port=3306 --user=root --password=123456 --protocol=tcp nexrag -e $sql 2>$null | Out-Null
  return ($LASTEXITCODE -eq 0)
}

try {
  # ---- 登录超管 ----
  $loginBody = @{ type="password"; username=$User; password=$Pass } | ConvertTo-Json -Compress
  $login = Invoke-RestMethod -Uri "$Api/auth/login" -Method Post -Body $loginBody -ContentType "application/json"
  if ($login.code -ne 0 -or -not $login.data.accessToken) { throw ("登录失败: " + ($login | ConvertTo-Json -Compress)) }
  $H = @{ Authorization = "Bearer " + $login.data.accessToken }
  Ok ("登录超管 (" + $User + ")")

  # ---- (A) ragkb 审批流 ----
  Write-Host "[1] ragkb 审批流" -ForegroundColor Cyan
  $kb = Post-J "/ragkbs" @{ name=$kbName; description="ops contract kb" } $H
  if ($kb.code -eq 0 -and $kb.data.id) { $kbId = [string]$kb.data.id; Ok ("建临时 KB (" + $kbId + ")") }
  else { Bad "建临时 KB" ($kb | ConvertTo-Json -Compress) }
  if (-not $kbId) { throw "临时 KB 未创建，审批断言无法进行" }

  $subA = Post-J "/ragkbs/approvals" @{ kbId=$kbId; action="publish"; reason="ops publish" } $H
  if ($subA.code -eq 0 -and $subA.data.id) { $apA = [string]$subA.data.id; Ok ("提交 publish 审批 (" + $apA + ")") }
  else { Bad "提交 publish 审批" ($subA | ConvertTo-Json -Compress) }
  if ($subA.data.status -eq "pending") { Ok "审批初始 status=pending" } else { Bad "审批初始 status 应 pending" ([string]$subA.data.status) }
  if ([string]$subA.data.kbId -eq $kbId -and $subA.data.action -eq "publish") { Ok "审批回显 kbId/action" } else { Bad "审批回显 kbId/action" ($subA.data | ConvertTo-Json -Compress) }

  if ($apA) {
    $hitP = In-List ("/ragkbs/approvals?status=pending&page=1&pageSize=100") $apA $H
    if ($hitP -ge 1) { Ok "列表 status=pending 命中" } else { Bad "列表 status=pending 命中" ("hit=" + $hitP) }

    $ap = Post-J ("/ragkbs/approvals/" + $apA + "/approve") $null $H
    if ($ap.code -eq 0 -and $ap.data.status -eq "approved") { Ok "approve -> status=approved" } else { Bad "approve" ($ap | ConvertTo-Json -Compress) }
    if ($ap.data.approverId -and [string]$ap.data.approverId -ne "0" -and $ap.data.decidedAt) { Ok "approve 记录 approverId/decidedAt" } else { Bad "approve 记录 approverId/decidedAt" ($ap.data | ConvertTo-Json -Compress) }
    $re = Post-W ("/ragkbs/approvals/" + $apA + "/approve") $null $H
    if ([int]$re.StatusCode -eq 400) { Ok "已 approved 再 approve -> 400" } else { Bad "已 approved 再 approve 应 400" ("status=" + $re.StatusCode) }
    $hitA = In-List ("/ragkbs/approvals?status=approved&page=1&pageSize=100") $apA $H
    if ($hitA -ge 1) { Ok "列表 status=approved 命中" } else { Bad "列表 status=approved 命中" ("hit=" + $hitA) }
  }

  $subB = Post-J "/ragkbs/approvals" @{ kbId=$kbId; action="offline"; reason="ops offline" } $H
  if ($subB.code -eq 0 -and $subB.data.id) { $apB = [string]$subB.data.id; Ok ("提交 offline 审批 (" + $apB + ")") }
  else { Bad "提交 offline 审批" ($subB | ConvertTo-Json -Compress) }
  if ($apB) {
    $noteText = "reject note " + $stamp
    $rj = Post-J ("/ragkbs/approvals/" + $apB + "/reject") @{ note=$noteText } $H
    if ($rj.code -eq 0 -and $rj.data.status -eq "rejected") { Ok "reject -> status=rejected" } else { Bad "reject" ($rj | ConvertTo-Json -Compress) }
    if ($rj.data.note -eq $noteText) { Ok "reject 回显 note" } else { Bad "reject 回显 note" ([string]$rj.data.note) }
    $rj2 = Post-W ("/ragkbs/approvals/" + $apB + "/reject") @{ note="again" } $H
    if ([int]$rj2.StatusCode -eq 400) { Ok "已 rejected 再 reject -> 400" } else { Bad "已 rejected 再 reject 应 400" ("status=" + $rj2.StatusCode) }
  }

  $badAction = Post-W "/ragkbs/approvals" @{ kbId=$kbId; action="destroy" } $H
  if ([int]$badAction.StatusCode -eq 400) { Ok "非法 action -> 400" } else { Bad "非法 action 应 400" ("status=" + $badAction.StatusCode) }
  $noKb = Post-W "/ragkbs/approvals" @{ action="publish" } $H
  if ([int]$noKb.StatusCode -eq 400) { Ok "缺 kbId -> 400" } else { Bad "缺 kbId 应 400" ("status=" + $noKb.StatusCode) }
  $unknownKb = Post-W "/ragkbs/approvals" @{ kbId=$unknownId; action="publish" } $H
  if ([int]$unknownKb.StatusCode -eq 404) { Ok "未知 kbId -> 404" } else { Bad "未知 kbId 应 404" ("status=" + $unknownKb.StatusCode) }
  $unknownAp = Post-W ("/ragkbs/approvals/" + $unknownId + "/approve") $null $H
  if ([int]$unknownAp.StatusCode -eq 404) { Ok "未知审批 approve -> 404" } else { Bad "未知审批 approve 应 404" ("status=" + $unknownAp.StatusCode) }
  $unknownRj = Post-W ("/ragkbs/approvals/" + $unknownId + "/reject") @{ note="x" } $H
  if ([int]$unknownRj.StatusCode -eq 404) { Ok "未知审批 reject -> 404" } else { Bad "未知审批 reject 应 404" ("status=" + $unknownRj.StatusCode) }
  $anonAp = Anon-W "/ragkbs/approvals"
  if ([int]$anonAp.StatusCode -eq 401) { Ok "匿名 GET approvals -> 401" } else { Bad "匿名 approvals 应 401" ("status=" + $anonAp.StatusCode) }

  # ---- (B) ragops 告警规则 ----
  Write-Host "[2] ragops 告警规则" -ForegroundColor Cyan
  $cf = Post-J "/ragops/alert-rules" @{ name=$ruleF; metric="engine_unavailable"; threshold=0; window="1d"; level="warning"; enabled=$true } $H
  if ($cf.code -eq 0 -and $cf.data.id) { $ruleFireId = [string]$cf.data.id; [void]$allRuleIds.Add($ruleFireId); Ok ("建规则 fire (" + $ruleFireId + ")") }
  else { Bad "建规则 fire" ($cf | ConvertTo-Json -Compress) }
  if ($cf.data.metric -eq "engine_unavailable" -and [double]$cf.data.threshold -eq 0 -and $cf.data.enabled -eq $true) { Ok "规则回显 metric/threshold/enabled" } else { Bad "规则回显" ($cf.data | ConvertTo-Json -Compress) }

  $cn = Post-J "/ragops/alert-rules" @{ name=$ruleN; metric="model_unavailable"; threshold=42; enabled=$true } $H
  if ($cn.code -eq 0 -and $cn.data.id) { $ruleNoopId = [string]$cn.data.id; [void]$allRuleIds.Add($ruleNoopId); Ok ("建规则 noop (" + $ruleNoopId + ")") }
  else { Bad "建规则 noop" ($cn | ConvertTo-Json -Compress) }
  if ($cn.data.window -eq "1d" -and $cn.data.level -eq "warning") { Ok "默认 window=1d / level=warning" } else { Bad "默认 window/level" ($cn.data | ConvertTo-Json -Compress) }

  $cb = Post-J "/ragops/alert-rules" @{ name=$ruleB; metric="bogus_metric_xyz"; threshold=1; enabled=$true } $H
  if ($cb.code -eq 0 -and $cb.data.id) { $ruleBadId = [string]$cb.data.id; [void]$allRuleIds.Add($ruleBadId); Ok "建规则 bad-metric（建时无白名单，允许）" }
  else { Bad "建规则 bad-metric" ($cb | ConvertTo-Json -Compress) }

  $cnt3 = List-Len ("/ragops/alert-rules?keyword=" + $stamp + "&page=1&pageSize=100") $H
  if ($cnt3 -ge 3) { Ok ("列表按 keyword 命中 (count=" + $cnt3 + ")") } else { Bad "列表 keyword 命中" ("count=" + $cnt3) }

  if ($ruleNoopId) {
    $pu = Put-J ("/ragops/alert-rules/" + $ruleNoopId) @{ name=$ruleN; metric="model_unavailable"; threshold=123.5; window="7d"; level="critical"; enabled=$false } $H
    if ($pu.code -eq 0 -and [double]$pu.data.threshold -eq 123.5 -and $pu.data.enabled -eq $false -and $pu.data.level -eq "critical") { Ok "PUT 改 threshold/enabled/level 生效" }
    else { Bad "PUT 改规则" ($pu | ConvertTo-Json -Compress) }
  }

  if ($ruleFireId) {
    $ev = Post-J ("/ragops/alert-rules/" + $ruleFireId + "/evaluate") $null $H
    if ($ev.code -eq 0 -and $ev.data.metric -eq "engine_unavailable") { Ok "evaluate 返回 metric" } else { Bad "evaluate metric" ($ev | ConvertTo-Json -Compress) }
    if ($ev.data.fired -eq $true) { Ok ("evaluate fired=true (value=" + $ev.data.value + ")") } else { Bad "evaluate 应 fired=true" ($ev | ConvertTo-Json -Compress) }
    if ($ev.data.event -and [string]$ev.data.event.ruleId -eq $ruleFireId) { Ok "fired 生成 event(ruleId 一致)" } else { Bad "fired 生成 event" ($ev | ConvertTo-Json -Compress) }
  }
  if ($ruleNoopId) {
    $ev2 = Post-J ("/ragops/alert-rules/" + $ruleNoopId + "/evaluate") $null $H
    if ($ev2.code -eq 0 -and $ev2.data.fired -eq $false) { Ok "evaluate 停用规则 fired=false（未判定）" } else { Bad "停用规则 evaluate 应 fired=false" ($ev2 | ConvertTo-Json -Compress) }
  }
  if ($ruleBadId) {
    $ev3 = Post-W ("/ragops/alert-rules/" + $ruleBadId + "/evaluate") $null $H
    if ([int]$ev3.StatusCode -eq 400) { Ok "evaluate 不支持指标 -> 400" } else { Bad "不支持指标 evaluate 应 400" ("status=" + $ev3.StatusCode) }
  }
  $evU = Post-W ("/ragops/alert-rules/" + $unknownId + "/evaluate") $null $H
  if ([int]$evU.StatusCode -eq 404) { Ok "evaluate 未知规则 -> 404" } else { Bad "evaluate 未知规则应 404" ("status=" + $evU.StatusCode) }

  $noName = Post-W "/ragops/alert-rules" @{ metric="engine_unavailable" } $H
  if ([int]$noName.StatusCode -eq 400) { Ok "缺 name -> 400" } else { Bad "缺 name 应 400" ("status=" + $noName.StatusCode) }
  $noMetric = Post-W "/ragops/alert-rules" @{ name=("ops-nometric-" + $stamp) } $H
  if ([int]$noMetric.StatusCode -eq 400) { Ok "缺 metric -> 400" } else { Bad "缺 metric 应 400" ("status=" + $noMetric.StatusCode) }
  $putU = Put-W ("/ragops/alert-rules/" + $unknownId) @{ name="x"; metric="engine_unavailable" } $H
  if ([int]$putU.StatusCode -eq 404) { Ok "未知 id PUT -> 404" } else { Bad "未知 id PUT 应 404" ("status=" + $putU.StatusCode) }
  $delU = Del-W ("/ragops/alert-rules/" + $unknownId) $H
  if ([int]$delU.StatusCode -eq 200) { Ok "未知 id DELETE -> 200（GORM 删除无行不报错）" } else { Bad "未知 id DELETE" ("status=" + $delU.StatusCode) }
  $delEmpty = Del-W "/ragops/alert-rules" $H
  if ([int]$delEmpty.StatusCode -eq 400) { Ok "批量删除缺 ids -> 400" } else { Bad "批量删除缺 ids 应 400" ("status=" + $delEmpty.StatusCode) }
  $anonOps = Anon-W "/ragops/alert-rules"
  if ([int]$anonOps.StatusCode -eq 401) { Ok "匿名 GET alert-rules -> 401" } else { Bad "匿名 alert-rules 应 401" ("status=" + $anonOps.StatusCode) }

  if ($ruleNoopId) {
    $d1 = Del-W ("/ragops/alert-rules/" + $ruleNoopId) $H
    if ([int]$d1.StatusCode -eq 200) { Ok "删单条规则 -> 200" } else { Bad "删单条规则" ("status=" + $d1.StatusCode) }
    $hitN = In-List ("/ragops/alert-rules?keyword=" + $ruleN + "&page=1&pageSize=50") $ruleNoopId $H
    if ($hitN -eq 0) { Ok "删后列表不含该规则" } else { Bad "删后仍含规则" ("hit=" + $hitN) }
  }
  $idsLeft = @($ruleFireId, $ruleBadId) | Where-Object { $_ }
  if ($idsLeft.Count -gt 0) {
    $dq = Del-W ("/ragops/alert-rules?ids=" + ($idsLeft -join ",")) $H
    if ([int]$dq.StatusCode -eq 200) { Ok ("批量删规则 -> 200 (" + ($idsLeft -join ",") + ")") } else { Bad "批量删规则" ("status=" + $dq.StatusCode) }
  }
  $hitEnd = List-Len ("/ragops/alert-rules?keyword=" + $stamp + "&page=1&pageSize=100") $H
  if ($hitEnd -eq 0) { Ok "按 keyword 复查 0 残留" } else { Bad "规则残留" ("count=" + $hitEnd) }
}
catch { Bad "fatal" $_.Exception.Message }
finally {
  Write-Host "[3] 清理与复查" -ForegroundColor Cyan
  if (-not $H) { Note "未登录，跳过资源清理" }
  else {
    try {
      foreach ($rid in $allRuleIds) { if ($rid) { Del-W ("/ragops/alert-rules/" + $rid) $H | Out-Null } }
      $idsCsv = ($allRuleIds | Where-Object { $_ }) -join ","
      if ($idsCsv) {
        if (Sql-Del ("DELETE FROM biz_rag_alert_event WHERE rule_id IN (" + $idsCsv + ")")) { Note "已清 biz_rag_alert_event (rule_id in $idsCsv)" }
        else { Note "biz_rag_alert_event 清理：mysql.exe 不可用，可能残留" }
      }
      if ($kbId) {
        if (Sql-Del ("DELETE FROM biz_rag_approval WHERE kb_id=" + $kbId)) { Note "已清 biz_rag_approval (kb_id=$kbId)" }
        else { Note "biz_rag_approval 清理：mysql.exe 不可用，可能残留" }
        Del-W ("/ragkbs/" + $kbId) $H | Out-Null
      }

      $left = 0
      if ($kbId) {
        if ([int](Get-W ("/ragkbs/" + $kbId) $H).StatusCode -ne 404) { $left++ }
        $ac = Sql-Scalar ("SELECT COUNT(*) FROM biz_rag_approval WHERE kb_id=" + $kbId)
        if ($null -ne $ac -and $ac -ne 0) { $left++ }
      }
      $rl = List-Len ("/ragops/alert-rules?keyword=" + $stamp + "&page=1&pageSize=100") $H
      if ($rl -ne 0) { $left++ }
      if ($idsCsv) {
        $ec = Sql-Scalar ("SELECT COUNT(*) FROM biz_rag_alert_event WHERE rule_id IN (" + $idsCsv + ")")
        if ($null -ne $ec -and $ec -ne 0) { $left++ }
      }
      if ($left -eq 0) { Ok "cleanup (0 leftover)" } else { Bad "cleanup" ("仍有 " + $left + " 项残留") }
    } catch { Bad "cleanup" $_.Exception.Message }
  }
}

Write-Host ("`n== contract-ops: PASS=" + $script:okN + " FAIL=" + $script:badN + " SKIP=" + $script:skipN + " ==")
if ($script:badN -gt 0) { exit 1 }