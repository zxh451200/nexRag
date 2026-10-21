# contract-maintenance.ps1 —— ragops 面板化运维契约（真实后端 + 真实 MySQL + native 引擎）。
#
# 覆盖 internal/modules/ragops/maintenance.go 新端点：
#   (1) GET  /ragops/maintenance/status            只读概览（对象存储 / 缓存 / 迁移 / 行数 / 最近备份）+ 匿名 401
#   (2) POST /ragops/maintenance/cache/clear       scope=all -> 200 cleared>=0；未知 scope -> 400
#   (3) POST /ragops/maintenance/reindex           临时 KB + 1 篇文档 -> 重建（ok>=1）-> 分块仍在；
#                                                   未知 KB -> 404；documentIds 25 个 -> 400；非法 kbId -> 400
#   (4) POST /ragops/maintenance/backup            导出当前租户 -> size>0 且 tables 含 biz_rag_kb；落对象存储（本地实现）
#   (5) GET  /ragops/maintenance/backups           列出刚生成的 key（仅本地/本地降级可枚举，S3 Skip）
#   (6) POST /ragops/maintenance/restore           dryRun 缺省 true 且行数一致；dryRun=false 缺 confirm -> 400；
#                                                   不存在 key -> 404；非法 key -> 400；confirm 真恢复（限 biz_rag_kb）-> 200
# finally 删文档 + 删库 + 删自造备份文件并复查 0 残留。
#
# 前置：① nexadmin-server 在 -BaseUrl（native 引擎，无需 Docker）；② 本机 MySQL（phpStudy 127.0.0.1:3306 库 nexrag）；
#   ③ 超管可登录；④ 对象存储建议设 NEXRAG_OBJSTORE_KIND=local + NEXRAG_OBJSTORE_LOCAL_DIR（让 blob 落盘、备份可枚举）。
# 用法：$env:NEXADMIN_SERVER_PORT='18080'; <起服务>; pwsh -File internal/deploy/rag/tools/contract-maintenance.ps1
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
function Cnt($x){ if ($null -eq $x) { 0 } else { @($x).Count } }

$root      = (Resolve-Path (Join-Path $PSScriptRoot "..\..\..\..")).Path
$objKind   = if ($env:NEXRAG_OBJSTORE_KIND) { $env:NEXRAG_OBJSTORE_KIND } else { "local" }
$objLocal  = if ($env:NEXRAG_OBJSTORE_LOCAL_DIR) { $env:NEXRAG_OBJSTORE_LOCAL_DIR } else { Join-Path $root "data\objects" }
$fallback  = if ($env:NEXRAG_BACKUP_DIR) { $env:NEXRAG_BACKUP_DIR } else { Join-Path $root "data\backups" }

$stamp    = Get-Date -Format "MMddHHmmss"
$kbName   = "maint-kb-" + $stamp
$docTitle = "maint-doc-" + $stamp
$token    = "nexmaintok" + $stamp
$unknownId = "999999999999999999"
$contentText = "nexRag 面板化运维契约正文。唯一令牌 " + $token + " 用于验证重建索引后文档分块仍在。运维备份恢复清缓存端到端。"
$contentB64  = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($contentText))

$H = $null
$kbId = $null; $docId = $null
$backupKey = $null; $backupKbCount = -1; $backupFilePath = $null

function Get-J($u, $h){ Invoke-RestMethod -Uri ("$Api$u") -Method Get -Headers $h }
function Get-W($u, $h){ Invoke-WebRequest -Uri ("$Api$u") -Method Get -Headers $h -SkipHttpErrorCheck -TimeoutSec 60 }
function Post-J($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-RestMethod -Uri ("$Api$u") -Method Post -Headers $h -Body $b -ContentType "application/json"
}
function Post-W($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-WebRequest -Uri ("$Api$u") -Method Post -Headers $h -Body $b -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 120
}
function Del-W($u, $h){ Invoke-WebRequest -Uri ("$Api$u") -Method Delete -Headers $h -SkipHttpErrorCheck -TimeoutSec 60 }
function Anon-W($u){ Invoke-WebRequest -Uri ("$Api$u") -Method Get -SkipHttpErrorCheck -TimeoutSec 30 }

# objectKeyToPath 把备份 key 还原成本机文件路径（本地对象存储 / 本地降级各自约定）。
function Backup-FilePath($key){
  if (-not $key) { return $null }
  $prefix = "maintenance/backup/"
  if ($key.StartsWith($prefix)) {
    $name = $key.Substring($prefix.Length)
    return (Join-Path (Join-Path $objLocal "maintenance\backup") $name)
  }
  return (Join-Path $fallback $key)
}

try {
  # ---- 登录超管 ----
  $loginBody = @{ type="password"; username=$User; password=$Pass } | ConvertTo-Json -Compress
  $login = Invoke-RestMethod -Uri "$Api/auth/login" -Method Post -Body $loginBody -ContentType "application/json"
  if ($login.code -ne 0 -or -not $login.data.accessToken) { throw ("登录失败: " + ($login | ConvertTo-Json -Compress)) }
  $H = @{ Authorization = "Bearer " + $login.data.accessToken }
  Ok ("登录超管 (" + $User + ")")

  # ---- (1) 运维状态 ----
  Write-Host "[1] GET /ragops/maintenance/status" -ForegroundColor Cyan
  $st = Get-J "/ragops/maintenance/status" $H
  if ($st.code -eq 0) { Ok "status -> 200" } else { Bad "status" ($st | ConvertTo-Json -Compress) }
  $kind = [string]$st.data.objectStore.kind
  if ($kind -in @("off","local","s3")) { Ok ("objectStore.kind=" + $kind) } else { Bad "objectStore.kind 非法" $kind }
  if ($null -ne $st.data.objectStore.enabled) { Ok ("objectStore.enabled=" + $st.data.objectStore.enabled) } else { Bad "缺少 objectStore.enabled" "" }
  if ($st.data.cache.driver) { Ok ("cache.driver=" + $st.data.cache.driver) } else { Bad "缺少 cache.driver" "" }
  if ([int]$st.data.migration.maxNo -ge 1) { Ok ("migration.maxNo=" + $st.data.migration.maxNo + " total=" + $st.data.migration.total) } else { Bad "migration.maxNo 应 >=1" ([string]$st.data.migration.maxNo) }
  $tables = @($st.data.tables)
  $kbTbl = @($tables | Where-Object { $_.table -eq "biz_rag_kb" })
  if ($kbTbl.Count -eq 1) { Ok ("tables 含 biz_rag_kb count=" + $kbTbl[0].count) } else { Bad "tables 应含 biz_rag_kb" ($tables | ConvertTo-Json -Compress) }
  if ($null -ne $st.data.backups) { Ok ("backups 字段存在 (n=" + (Cnt $st.data.backups) + ")") } else { Bad "缺少 backups 字段" "" }
  $anon = Anon-W "/ragops/maintenance/status"
  if ([int]$anon.StatusCode -eq 401) { Ok "匿名 status -> 401" } else { Bad "匿名 status 应 401" ("status=" + $anon.StatusCode) }

  # ---- (2) 清缓存 ----
  Write-Host "[2] POST /ragops/maintenance/cache/clear" -ForegroundColor Cyan
  $cc = Post-J "/ragops/maintenance/cache/clear" @{ scope="all" } $H
  if ($cc.code -eq 0 -and $cc.data.scope -eq "all") { Ok ("cache/clear all -> scope=all cleared=" + $cc.data.cleared) } else { Bad "cache/clear all" ($cc | ConvertTo-Json -Compress) }
  if ([int]$cc.data.cleared -ge 0) { Ok ("cleared >= 0 (" + $cc.data.cleared + ")") } else { Bad "cleared 应 >=0" ([string]$cc.data.cleared) }
  $cw = Post-W "/ragops/maintenance/cache/clear" @{ scope="bogus" } $H
  if ([int]$cw.StatusCode -eq 400) { Ok "未知 scope -> 400" } else { Bad "未知 scope 应 400" ("status=" + $cw.StatusCode) }
  $cc2 = Post-J "/ragops/maintenance/cache/clear" @{ scope="channel-token" } $H
  if ($cc2.code -eq 0 -and $cc2.data.scope -eq "channel-token") { Ok "cache/clear channel-token -> 200" } else { Bad "cache/clear channel-token" ($cc2 | ConvertTo-Json -Compress) }

  # ---- (3) 重建索引 ----
  Write-Host "[3] POST /ragops/maintenance/reindex" -ForegroundColor Cyan
  $kb = Post-J "/ragkbs" @{ name=$kbName; description="maintenance contract kb" } $H
  if ($kb.code -eq 0 -and $kb.data.id) { $kbId = [string]$kb.data.id; Ok ("建临时 KB (" + $kbId + ")") }
  else { throw ("建库失败: " + ($kb | ConvertTo-Json -Compress)) }
  if ($kb.data.engineDatasetId) { Ok "KB engineDatasetId 非空" } else { Bad "KB engineDatasetId 应非空" "" }

  $doc = Post-J "/ragdocs" @{ kbId=$kbId; title=$docTitle; filename="maint.txt"; contentType="text/plain"; content=$contentB64 } $H
  if ($doc.code -eq 0 -and $doc.data.id) { $docId = [string]$doc.data.id; Ok ("上传文档 (" + $docId + ")") }
  else { throw ("上传失败: " + ($doc | ConvertTo-Json -Compress)) }
  if ($doc.data.status -eq "done") { Ok "文档 status=done（native 同步解析）" } else { Bad "文档 status 应 done" ("status=" + $doc.data.status) }
  if ([int]$doc.data.chunkCount -ge 1) { Ok ("文档 chunkCount=" + $doc.data.chunkCount) } else { Bad "文档 chunkCount 应 >=1" ("chunkCount=" + $doc.data.chunkCount) }

  $ri = Post-J "/ragops/maintenance/reindex" @{ kbId=$kbId } $H
  if ($ri.code -eq 0) { Ok ("reindex -> 200 total=" + $ri.data.total + " ok=" + $ri.data.ok + " failed=" + $ri.data.failed + " skipped=" + $ri.data.skipped) }
  else { Bad "reindex" ($ri | ConvertTo-Json -Compress) }
  if ([int]$ri.data.total -ge 1 -and [int]$ri.data.ok -ge 1) { Ok "reindex ok>=1" } else { Bad "reindex 应 ok>=1" ($ri | ConvertTo-Json -Compress) }

  $ch = Get-J ("/ragdocs/" + $docId + "/chunks") $H
  if ($ch.code -eq 0 -and (Cnt $ch.data) -ge 1) { Ok ("重建后分块仍在 (n=" + (Cnt $ch.data) + ")") } else { Bad "重建后分块应 >=1" ($ch | ConvertTo-Json -Compress) }
  $tokHit = @($ch.data | Where-Object { $_.content -and $_.content.Contains($token) }).Count
  if ($tokHit -ge 1) { Ok "重建后分块含唯一令牌" } else { Bad "重建后分块应含唯一令牌" ("tokenHits=" + $tokHit) }

  $ru = Post-W "/ragops/maintenance/reindex" @{ kbId=$unknownId } $H
  if ([int]$ru.StatusCode -eq 404) { Ok "未知 KB reindex -> 404" } else { Bad "未知 KB reindex 应 404" ("status=" + $ru.StatusCode) }
  $fakeIds = @(1..25 | ForEach-Object { [string](100000000000000000 + $_) })
  $rbig = Post-W "/ragops/maintenance/reindex" @{ kbId=$kbId; documentIds=$fakeIds } $H
  if ([int]$rbig.StatusCode -eq 400) { Ok "documentIds 25 个 -> 400（超量）" } else { Bad "documentIds 超量应 400" ("status=" + $rbig.StatusCode) }
  $rbad = Post-W "/ragops/maintenance/reindex" @{ kbId="abc" } $H
  if ([int]$rbad.StatusCode -eq 400) { Ok "非法 kbId -> 400" } else { Bad "非法 kbId 应 400" ("status=" + $rbad.StatusCode) }

  # ---- (4) 备份 ----
  Write-Host "[4] POST /ragops/maintenance/backup" -ForegroundColor Cyan
  $bk = Post-J "/ragops/maintenance/backup" $null $H
  if ($bk.code -eq 0 -and $bk.data.key) { $backupKey = [string]$bk.data.key; Ok ("backup -> key=" + $backupKey) }
  else { Bad "backup" ($bk | ConvertTo-Json -Compress) }
  if ([int]$bk.data.size -gt 0) { Ok ("backup size=" + $bk.data.size) } else { Bad "backup size 应 >0" ([string]$bk.data.size) }
  $backupKbCount = [int]$bk.data.tables.biz_rag_kb
  if ($backupKbCount -ge 1) { Ok ("backup tables.biz_rag_kb=" + $backupKbCount) } else { Bad "backup 应含 biz_rag_kb 且 >=1" ($bk.data.tables | ConvertTo-Json -Compress) }
  $backupFilePath = Backup-FilePath $backupKey
  if ($backupFilePath -and (Test-Path $backupFilePath)) { Ok ("备份文件已落盘 (" + $backupFilePath + ")") } else { Bad "备份文件应落盘" ([string]$backupFilePath) }

  # ---- (5) 备份列表 ----
  Write-Host "[5] GET /ragops/maintenance/backups" -ForegroundColor Cyan
  if ($objKind -in @("local","off")) {
    $bl = Get-J "/ragops/maintenance/backups" $H
    if ($bl.code -eq 0) { Ok ("backups -> 200 (n=" + (Cnt $bl.data.items) + ")") } else { Bad "backups" ($bl | ConvertTo-Json -Compress) }
    $hit = @($bl.data.items | Where-Object { $_.key -eq $backupKey }).Count
    if ($hit -ge 1) { Ok "backups 列出刚生成的 key" } else { Bad "backups 应含刚生成的 key" ("key=" + $backupKey) }
  } else {
    Skip "对象存储 kind=s3：Store 接口无列举能力，跳过 backups 列表断言"
  }

  # ---- (6) 恢复 ----
  Write-Host "[6] POST /ragops/maintenance/restore" -ForegroundColor Cyan
  $rd = Post-J "/ragops/maintenance/restore" @{ key=$backupKey } $H
  if ($rd.code -eq 0 -and $rd.data.dryRun -eq $true) { Ok "restore 缺省 dryRun=true" } else { Bad "restore 缺省应 dryRun=true" ($rd | ConvertTo-Json -Compress) }
  if ([int]$rd.data.tables.biz_rag_kb -eq $backupKbCount) { Ok ("restore dryRun 行数与 backup 一致 (" + $rd.data.tables.biz_rag_kb + ")") } else { Bad "restore dryRun 行数应一致" ("dry=" + $rd.data.tables.biz_rag_kb) }
  $rnc = Post-W "/ragops/maintenance/restore" @{ key=$backupKey; dryRun=$false } $H
  if ([int]$rnc.StatusCode -eq 400) { Ok "dryRun=false 缺 confirm -> 400" } else { Bad "dryRun=false 缺 confirm 应 400" ("status=" + $rnc.StatusCode) }
  $rnf = Post-W "/ragops/maintenance/restore" @{ key="20990101000000.json" } $H
  if ([int]$rnf.StatusCode -eq 404) { Ok "不存在的 key -> 404" } else { Bad "不存在 key 应 404" ("status=" + $rnf.StatusCode) }
  $rbad2 = Post-W "/ragops/maintenance/restore" @{ key="../evil.json" } $H
  if ([int]$rbad2.StatusCode -eq 400) { Ok "非法 key -> 400" } else { Bad "非法 key 应 400" ("status=" + $rbad2.StatusCode) }
  $rr = Post-J "/ragops/maintenance/restore" @{ key=$backupKey; dryRun=$false; confirm=$true; tables=@("biz_rag_kb") } $H
  if ($rr.code -eq 0 -and $rr.data.dryRun -eq $false -and [int]$rr.data.restored -ge 1) { Ok ("restore confirm 真恢复 biz_rag_kb (restored=" + $rr.data.restored + ")") }
  else { Bad "restore confirm 真恢复" ($rr | ConvertTo-Json -Compress) }
}
catch { Bad "fatal" $_.Exception.Message }
finally {
  Write-Host "[7] 清理与复查" -ForegroundColor Cyan
  if (-not $H) { Note "未登录，跳过资源清理" }
  else {
    try {
      if ($docId) { Del-W ("/ragdocs/" + $docId) $H | Out-Null }
      if ($kbId)  { Del-W ("/ragkbs/"  + $kbId)  $H | Out-Null }
      if ($backupFilePath -and (Test-Path $backupFilePath)) {
        try { [System.IO.File]::Delete($backupFilePath); Note ("已删自造备份文件 " + $backupFilePath) }
        catch { Note ("备份文件删除失败（残留）：" + $backupFilePath) }
      }
      $left = 0
      if ($kbId  -and [int](Get-W ("/ragkbs/"  + $kbId)  $H).StatusCode -ne 404) { $left++ }
      if ($docId -and [int](Get-W ("/ragdocs/" + $docId) $H).StatusCode -ne 404) { $left++ }
      if ($objKind -in @("local","off") -and $backupKey) {
        $bl2 = Get-W "/ragops/maintenance/backups" $H
        if ([int]$bl2.StatusCode -eq 200) {
          $still = @(($bl2.Content | ConvertFrom-Json).data.items | Where-Object { $_.key -eq $backupKey }).Count
          if ($still -ne 0) { $left++ }
        }
      }
      if ($left -eq 0) { Ok "cleanup (0 leftover)" } else { Bad "cleanup" ("仍有 " + $left + " 项残留") }
    } catch { Bad "cleanup" $_.Exception.Message }
  }
}

Write-Host ("`n== contract-maintenance: PASS=" + $script:okN + " FAIL=" + $script:badN + " SKIP=" + $script:skipN + " ==")
if ($script:badN -gt 0) { exit 1 }