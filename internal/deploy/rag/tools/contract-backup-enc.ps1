# contract-backup-enc.ps1 —— 备份落盘加密（AES/SM4 自动判别）端到端契约（真实后端 + 真实 MySQL + 本地对象存储）。
#   自起一个带「国密 + 备份加密」环境变量的 nexadmin-server 实例（默认 18082），验证：
#   (1) 匿名 POST /ragops/maintenance/backup -> 401
#   (2) GET  /ragops/crypto/status -> backupEncrypt=true / backupCipher="sm4"
#   (3) POST /ragops/maintenance/backup -> encrypted=true / key 以 .json.enc 结尾 / size>0 / tables.biz_rag_kb>=1
#   (4) 读落盘文件核验密文：<objLocal>/maintenance/backup/<name> 以 "sm4:v1:" 开头且不含 "biz_rag_kb"（非明文 JSON）
#   (5) POST /ragops/maintenance/restore {key,dryRun:true} -> 200 且各表行数与备份一致、unknownTables 为空
#   (6) 篡改密文中间字符 -> dryRun -> 400（解密失败；非 500、不 panic）
#   (7) 明文兼容：手工写一份 <ts>.json 明文备份 -> dryRun -> 200（明文/加密混存皆可恢复）
#   (8) 清理两份备份文件 -> GET backups 复查 0 残留（只读库、不改库）
# finally 只按 PID 停掉自己起的进程，删除本轮产生的备份文件。
#
# 前置：① 本机 MySQL（phpStudy 127.0.0.1:3306 库 nexrag）；② go 可用（未给 -ServerExe 时自建）；③ 超管可登录。
# 用法：pwsh -File internal/deploy/rag/tools/contract-backup-enc.ps1 [-ServerPort 18082] [-ServerExe <nexadmin-server.exe>]
param(
  [string]$ServerExe = "",
  [int]$ServerPort   = 18082,
  [string]$ObjLocalDir = "",
  [string]$User      = "admin",
  [string]$Pass      = "Admin@12345",
  [string]$MysqlExe  = "",
  [string]$DbHost    = "127.0.0.1",
  [int]$DbPort       = 3306,
  [string]$DbUser    = "root",
  [string]$DbPass    = "123456",
  [string]$DbName    = "nexrag"
)
$ErrorActionPreference = "Stop"
$root = (Resolve-Path (Join-Path $PSScriptRoot "..\..\..\..")).Path
if (-not $ObjLocalDir) { $ObjLocalDir = Join-Path $root "data\objects-enc" }
$objLocal = $ObjLocalDir
$Base = "http://127.0.0.1:$ServerPort"
$Api  = $Base + "/api/v1"

$script:okN = 0; $script:badN = 0; $script:skipN = 0
function Ok($m){ $script:okN++; Write-Host ("  [PASS] " + $m) -ForegroundColor Green }
function Bad($m, $e){ $script:badN++; Write-Host ("  [FAIL] " + $m + " :: " + $e) -ForegroundColor Red }
function Note($m){ Write-Host ("  [note] " + $m) -ForegroundColor DarkGray }
function Skip($m){ $script:skipN++; Write-Host ("  [SKIP] " + $m) -ForegroundColor Yellow }
function Cnt($x){ if ($null -eq $x) { 0 } else { @($x).Count } }
function PropCount($o){ if ($null -eq $o) { 0 } else { @($o.psobject.Properties).Count } }

function Get-J($u, $h){ Invoke-RestMethod -Uri ("$Api$u") -Method Get -Headers $h -TimeoutSec 30 }
function Get-W($u, $h){ Invoke-WebRequest -Uri ("$Api$u") -Method Get -Headers $h -SkipHttpErrorCheck -TimeoutSec 60 }
function Post-J($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-RestMethod -Uri ("$Api$u") -Method Post -Headers $h -Body $b -ContentType "application/json" -TimeoutSec 60
}
function Post-W($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-WebRequest -Uri ("$Api$u") -Method Post -Headers $h -Body $b -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 120
}
function Anon-Post($u){ Invoke-WebRequest -Uri ("$Api$u") -Method Post -Body "{}" -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 30 }

function Wait-Http($url, $seconds) {
  $deadline = (Get-Date).AddSeconds($seconds)
  while ((Get-Date) -lt $deadline) {
    try { $r = Invoke-WebRequest -Uri $url -SkipHttpErrorCheck -TimeoutSec 3; if ($r -and [int]$r.StatusCode -ge 200 -and [int]$r.StatusCode -lt 300) { return $true } } catch {}
    Start-Sleep -Milliseconds 700
  }
  return $false
}
function Port-Busy($p){ try { $c = New-Object Net.Sockets.TcpClient; $c.Connect('127.0.0.1', $p); $c.Close(); return $true } catch { return $false } }

# 备份 key -> 本机文件路径（本地对象存储：<localDir>/maintenance/backup/<name>）。
function Backup-FilePath($key){
  if (-not $key) { return $null }
  $prefix = "maintenance/backup/"
  if ($key.StartsWith($prefix)) {
    $name = $key.Substring($prefix.Length)
    return (Join-Path (Join-Path $objLocal "maintenance\backup") $name)
  }
  return (Join-Path $objLocal $key)
}

# ---- MySQL 客户端定位（长选项，兼容 phpStudy）----
if (-not $MysqlExe) {
  if ($env:NEXRAG_MYSQL_EXE) { $MysqlExe = $env:NEXRAG_MYSQL_EXE }
  elseif (Test-Path 'D:\chengxu\phpstudy_pro\Extensions\MySQL8.0.12\bin\mysql.exe') { $MysqlExe = 'D:\chengxu\phpstudy_pro\Extensions\MySQL8.0.12\bin\mysql.exe' }
  else { $c = Get-Command mysql -ErrorAction SilentlyContinue; if ($c) { $MysqlExe = $c.Source } }
}
function Mysql-Raw($sql){
  $out = & $MysqlExe --host=$DbHost --port=$DbPort --user=$DbUser --password=$DbPass --protocol=tcp -N -B -e $sql 2>$null
  return (($out | Out-String).Trim())
}

$stamp = Get-Date -Format "MMddHHmmss"
$envKeyHex = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"

$H = $null; $sproc = $null
$encKey = $null; $encFile = $null; $backupKbCount = -1; $backupTableCount = -1
$manualKey = $null; $manualFile = $null

if (-not $MysqlExe -or -not (Test-Path $MysqlExe)) { Write-Host ("[FAIL] MySQL 客户端未找到（用 -MysqlExe 指定）: " + $MysqlExe) -ForegroundColor Red; exit 2 }
if (-not $ServerExe) {
  $ServerExe = Join-Path $env:TEMP "nexadmin-server-backupenc.exe"
  Write-Host "[0] 未提供 -ServerExe，自建 nexadmin-server" -ForegroundColor Cyan
  Push-Location $root
  try { go build -o $ServerExe ./cmd/server; if ($LASTEXITCODE -ne 0) { throw "go build 失败" } } finally { Pop-Location }
}
if (-not (Test-Path $ServerExe)) { Write-Host ("[FAIL] ServerExe 不存在: " + $ServerExe) -ForegroundColor Red; exit 2 }

# 端口：默认 18082，被占则 18083。
if (Port-Busy $ServerPort) {
  $ServerPort = 18083
  $Base = "http://127.0.0.1:$ServerPort"
  $Api  = $Base + "/api/v1"
  Note ("18082 被占用，改用 " + $ServerPort)
}

# 环境变量：国密 + 备份落盘加密 + 本地对象存储（名字与 internal/ragcrypto、internal/ragstore 完全一致）。
$env:NEXADMIN_SERVER_PORT      = "$ServerPort"
$env:NEXRAG_CRYPTO_ALGO        = "sm4"
$env:NEXRAG_DIGEST             = "sm3"
$env:NEXRAG_CRYPTO_KEY         = $envKeyHex
$env:NEXRAG_BACKUP_ENCRYPT     = "1"
$env:NEXRAG_OBJSTORE_KIND      = "local"
$env:NEXRAG_OBJSTORE_LOCAL_DIR = $objLocal

try {
  Write-Host ("[0] 启第二个 nexadmin-server ($Base)，备份加密=SM4-GCM，对象存储=local(" + $objLocal + ")") -ForegroundColor Cyan
  $sproc = Start-Process -FilePath $ServerExe -WorkingDirectory $root -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $env:TEMP "contract-backupenc-server.out.log") -RedirectStandardError (Join-Path $env:TEMP "contract-backupenc-server.err.log")
  if (-not (Wait-Http "$Base/healthz" 60)) { throw ("nexadmin-server($ServerPort) 未就绪") }
  Ok ("server up ($Base)")

  Write-Host "[1] 匿名 POST /ragops/maintenance/backup -> 401" -ForegroundColor Cyan
  $a1 = Anon-Post "/ragops/maintenance/backup"
  if ([int]$a1.StatusCode -eq 401) { Ok "匿名 backup -> 401" } else { Bad "匿名 backup 应 401" ("status=" + $a1.StatusCode) }

  Write-Host "[2] 登录超管 + GET /ragops/crypto/status" -ForegroundColor Cyan
  $loginBody = @{ type="password"; username=$User; password=$Pass } | ConvertTo-Json -Compress
  $login = Invoke-RestMethod -Uri "$Api/auth/login" -Method Post -Body $loginBody -ContentType "application/json"
  if ($login.code -ne 0 -or -not $login.data.accessToken) { throw ("登录失败: " + ($login | ConvertTo-Json -Compress)) }
  $H = @{ Authorization = "Bearer " + $login.data.accessToken }
  Ok ("login (" + $User + ")")
  $st = Get-J "/ragops/crypto/status" $H
  if ($st.code -eq 0) { Ok "crypto/status -> 200" } else { Bad "crypto/status" ($st | ConvertTo-Json -Compress) }
  if ($st.data.backupEncrypt -eq $true) { Ok "backupEncrypt=true" } else { Bad "backupEncrypt 应 true" ([string]$st.data.backupEncrypt) }
  if ([string]$st.data.backupCipher -eq "sm4") { Ok "backupCipher=sm4" } else { Bad "backupCipher 应 sm4" ([string]$st.data.backupCipher) }

  Write-Host "[3] POST /ragops/maintenance/backup -> 加密落盘" -ForegroundColor Cyan
  $bk = Post-J "/ragops/maintenance/backup" $null $H
  if ($bk.code -eq 0 -and $bk.data.key) { $encKey = [string]$bk.data.key; Ok ("backup -> key=" + $encKey) }
  else { Bad "backup" ($bk | ConvertTo-Json -Compress) }
  if ($bk.data.encrypted -eq $true) { Ok "encrypted=true" } else { Bad "encrypted 应 true" ([string]$bk.data.encrypted) }
  if ($encKey -and $encKey.EndsWith(".json.enc")) { Ok "key 以 .json.enc 结尾" } else { Bad "key 应以 .json.enc 结尾" ([string]$encKey) }
  if ([int]$bk.data.size -gt 0) { Ok ("backup size=" + $bk.data.size) } else { Bad "backup size 应 >0" ([string]$bk.data.size) }
  $backupKbCount = [int]$bk.data.tables.biz_rag_kb
  if ($backupKbCount -ge 1) { Ok ("backup tables.biz_rag_kb=" + $backupKbCount) } else { Bad "backup 应含 biz_rag_kb 且 >=1" ($bk.data.tables | ConvertTo-Json -Compress) }
  $backupTableCount = PropCount $bk.data.tables

  Write-Host "[4] 读落盘文件核验密文（sm4:v1: 前缀、非明文）" -ForegroundColor Cyan
  $encFile = Backup-FilePath $encKey
  if ($encFile -and (Test-Path $encFile)) { Ok ("备份文件已落盘 (" + $encFile + ")") } else { Bad "备份文件应落盘" ([string]$encFile) }
  $encText = if ($encFile -and (Test-Path $encFile)) { [IO.File]::ReadAllText($encFile) } else { "" }
  $head = if ($encText.Length -gt 16) { $encText.Substring(0, 16) } else { $encText }
  if ($encText.StartsWith("sm4:v1:")) { Ok "密文以 sm4:v1: 开头（走 SM4-GCM）" } else { Bad "密文应以 sm4:v1: 开头" ("head=" + $head) }
  if ($encText -notlike "*biz_rag_kb*") { Ok "密文不含 biz_rag_kb（确实是密文，非明文 JSON）" } else { Bad "密文不应含 biz_rag_kb" "" }

  Write-Host "[5] POST /ragops/maintenance/restore {key,dryRun:true} -> 行数一致 / unknownTables 空" -ForegroundColor Cyan
  $rd = Post-J "/ragops/maintenance/restore" @{ key=$encKey; dryRun=$true } $H
  if ($rd.code -eq 0 -and $rd.data.dryRun -eq $true) { Ok "restore dryRun -> 200" } else { Bad "restore dryRun" ($rd | ConvertTo-Json -Compress) }
  if ([int]$rd.data.tables.biz_rag_kb -eq $backupKbCount) { Ok ("restore dryRun 行数与 backup 一致 (biz_rag_kb=" + $rd.data.tables.biz_rag_kb + ")") } else { Bad "restore dryRun 行数应一致" ("dry=" + $rd.data.tables.biz_rag_kb + " backup=" + $backupKbCount) }
  if ((PropCount $rd.data.tables) -eq $backupTableCount) { Ok ("restore dryRun 表数与备份一致 (" + $backupTableCount + ")") } else { Bad "restore dryRun 表数应一致" ("dry=" + (PropCount $rd.data.tables) + " backup=" + $backupTableCount) }
  if ((Cnt $rd.data.unknownTables) -eq 0) { Ok "unknownTables 为空" } else { Bad "unknownTables 应空" ($rd.data.unknownTables | ConvertTo-Json -Compress) }
  if ((Cnt $rd.data.missingTables) -eq 0) { Ok "missingTables 为空" } else { Bad "missingTables 应空" ($rd.data.missingTables | ConvertTo-Json -Compress) }

  Write-Host "[6] 篡改密文中间字符 -> dryRun -> 400（解密失败，非 500）" -ForegroundColor Cyan
  if ($encFile -and (Test-Path $encFile)) {
    $t = [IO.File]::ReadAllText($encFile)
    # 改「中间」字符：base64 末字符只有高位有效（低位会被丢弃），改末字符可能解码出完全相同的字节 -> 断言抖动；
    # 中间字符必然改变解码结果，GCM 认证必定失败 -> 稳定 400。
    $mid = [int]($t.Length / 2)
    $ch = $t[$mid]
    $rep = if ($ch -eq "A") { "B" } else { "A" }
    $tampered = $t.Substring(0, $mid) + $rep + $t.Substring($mid + 1)
    [IO.File]::WriteAllText($encFile, $tampered, (New-Object System.Text.UTF8Encoding($false)))
    $rt = Post-W "/ragops/maintenance/restore" @{ key=$encKey; dryRun=$true } $H
    if ([int]$rt.StatusCode -eq 400) { Ok "篡改密文 -> 400（非 500）" } else { Bad "篡改密文应 400" ("status=" + $rt.StatusCode) }
  } else { Skip "无落盘文件，跳过篡改断言" }

  Write-Host "[7] 明文兼容：手工写 <ts>.json 明文备份 -> dryRun -> 200" -ForegroundColor Cyan
  $tid = Mysql-Raw ("SELECT tenant_id FROM " + $DbName + ".biz_rag_kb ORDER BY id ASC LIMIT 1")
  if (-not $tid) { $tid = "1" }
  $manualName = $stamp + ".json"
  $manualKey  = "maintenance/backup/" + $manualName
  $manualFile = Backup-FilePath $manualKey
  $manualDoc = @{
    version   = 1
    createdAt = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
    tenantId  = [string]$tid
    tables    = @{ "biz_rag_kb" = @(@{ id = "1"; name = ("bakenc-manual-" + $stamp) }) }
  } | ConvertTo-Json -Depth 8 -Compress
  $mDir = Split-Path -Parent $manualFile
  if (-not (Test-Path $mDir)) { New-Item -ItemType Directory -Force -Path $mDir | Out-Null }
  [IO.File]::WriteAllText($manualFile, $manualDoc, (New-Object System.Text.UTF8Encoding($false)))
  $rm = Post-J "/ragops/maintenance/restore" @{ key=$manualKey; dryRun=$true } $H
  if ($rm.code -eq 0 -and [int]$rm.data.tables.biz_rag_kb -eq 1) { Ok "明文备份 dryRun -> 200 (biz_rag_kb=1)" } else { Bad "明文备份 dryRun 应 200 且 biz_rag_kb=1" ($rm | ConvertTo-Json -Compress) }
  if ((Cnt $rm.data.unknownTables) -eq 0) { Ok "明文备份 unknownTables 为空" } else { Bad "明文备份 unknownTables 应空" ($rm.data.unknownTables | ConvertTo-Json -Compress) }
}
catch { Bad "fatal" $_.Exception.Message }
finally {
  Write-Host "[8] 清理与复查（删本轮备份文件 -> 0 残留）" -ForegroundColor Cyan
  try {
    foreach ($fp in @($encFile, $manualFile)) {
      if ($fp -and (Test-Path $fp)) {
        try { [IO.File]::Delete($fp); Note ("已删 " + $fp) } catch { Bad "删文件失败" ([string]$fp) }
      }
    }
    $left = 0
    if ($encFile    -and (Test-Path $encFile))    { $left++ }
    if ($manualFile -and (Test-Path $manualFile)) { $left++ }
    if ($left -eq 0) { Ok "备份文件 0 残留" } else { Bad "备份文件仍有残留" ([string]$left) }
    if ($H) {
      $bl = Get-J "/ragops/maintenance/backups" $H
      if ($bl.code -eq 0) {
        $still = @($bl.data.items | Where-Object { $_.key -eq $encKey -or $_.key -eq $manualKey })
        if ((Cnt $still) -eq 0) { Ok "GET /ragops/maintenance/backups 复查：无本轮 key" } else { Bad "GET backups 仍含本轮 key" ($still | ConvertTo-Json -Compress) }
      } else { Bad "backups" ($bl | ConvertTo-Json -Compress) }
    } else { Note "未登录，跳过 API 复查" }
  } catch { Bad "cleanup" $_.Exception.Message }
  if ($sproc -and -not $sproc.HasExited) {
    try { Stop-Process -Id $sproc.Id -Force -ErrorAction SilentlyContinue; Write-Host ("  [cleanup] 已停止自带 server PID=" + $sproc.Id) -ForegroundColor DarkGray } catch {}
  }
}

Write-Host ""
Write-Host ("== contract-backup-enc: PASS=" + $script:okN + " FAIL=" + $script:badN + " SKIP=" + $script:skipN + " ==")
if ($script:badN -gt 0) { exit 1 }
