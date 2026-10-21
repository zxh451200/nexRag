# quickstart.ps1 —— nexRag「非 Docker 一键起 + 自检」（给人用，不是门禁脚本）
#   前置自检 -> 构建 -> 起服务 -> 健康检查 -> 打印开箱清单；-Stop 一键停（只按 PID 停本脚本起过的进程）。
#   本机没装 Docker 时用它替代 docker-compose：默认 native 本地引擎，零外部依赖。
#
# 用法：
#   pwsh -File internal/deploy/rag/tools/quickstart.ps1                 # 构建并起服务(18080)
#   pwsh -File internal/deploy/rag/tools/quickstart.ps1 -WithMock       # 额外起 mockmodel(19090)
#   pwsh -File internal/deploy/rag/tools/quickstart.ps1 -SkipBuild      # 跳过构建，直接起
#   pwsh -File internal/deploy/rag/tools/quickstart.ps1 -Stop           # 停掉本脚本起过的进程
param(
  [int]$Port = 18080,
  [switch]$WithMock,
  [int]$MockPort = 19090,
  [switch]$SkipBuild,
  [switch]$Stop
)
$ErrorActionPreference = "Stop"
Set-Variable -Name PSNativeCommandUseErrorActionPreference -Value $false -Scope Global -ErrorAction SilentlyContinue

$root = (Resolve-Path (Join-Path $PSScriptRoot "..\..\..\..")).Path
$Base    = "http://127.0.0.1:$Port"
$Api     = "$Base/api/v1"
$Health  = "$Base/healthz"
$MockUrl = "http://127.0.0.1:$MockPort"

$dbHost = if ($env:NEXRAG_QS_DB_HOST) { $env:NEXRAG_QS_DB_HOST } else { "127.0.0.1" }
$dbPort = if ($env:NEXRAG_QS_DB_PORT) { $env:NEXRAG_QS_DB_PORT } else { "3306" }
$dbUser = if ($env:NEXRAG_QS_DB_USER) { $env:NEXRAG_QS_DB_USER } else { "root" }
$dbPass = if ($env:NEXRAG_QS_DB_PASS) { $env:NEXRAG_QS_DB_PASS } else { "123456" }

function Say  ($m, $c = "Gray") { Write-Host $m -ForegroundColor $c }
function Head ($m) { Write-Host ("`n=== " + $m + " ===") -ForegroundColor Cyan }

function Get-RunDir {
  $cands = @(
    (Join-Path $root ".run"),
    (Join-Path $root "data\.run"),
    (Join-Path $env:TEMP "nexrag-run")
  )
  foreach ($c in $cands) {
    $ignored = $false
    try { git -C $root check-ignore -q -- $c 2>$null; $ignored = ($LASTEXITCODE -eq 0) } catch { $ignored = $false }
    if ($ignored) { return @{ path = $c; ignored = $true } }
  }
  return @{ path = (Join-Path $env:TEMP "nexrag-run"); ignored = $false }
}

function Test-PortOpen([int]$p) {
  try {
    $tc = New-Object System.Net.Sockets.TcpClient
    $iar = $tc.BeginConnect("127.0.0.1", $p, $null, $null)
    $ok = $iar.AsyncWaitHandle.WaitOne(600)
    if ($ok) { $tc.EndConnect($iar) | Out-Null }
    $tc.Close()
    return $ok
  } catch { return $false }
}

function Wait-Health([string]$url, [int]$seconds) {
  $deadline = (Get-Date).AddSeconds($seconds)
  while ((Get-Date) -lt $deadline) {
    try {
      $r = Invoke-WebRequest -Uri $url -SkipHttpErrorCheck -TimeoutSec 3
      if ($r -and $r.StatusCode -ge 200 -and $r.StatusCode -lt 300) { return $true }
    } catch {}
    Start-Sleep -Milliseconds 700
  }
  return $false
}

function Find-Mysql {
  if ($env:NEXRAG_MYSQL_EXE -and (Test-Path $env:NEXRAG_MYSQL_EXE)) { return $env:NEXRAG_MYSQL_EXE }
  $p = 'D:\chengxu\phpstudy_pro\Extensions\MySQL8.0.12\bin\mysql.exe'
  if (Test-Path $p) { return $p }
  $c = (Get-Command mysql -ErrorAction SilentlyContinue).Source
  if ($c) { return $c }
  return $null
}

function Invoke-MySql([string]$exe, [string]$sql) {
  $a = @("--host=$dbHost", "--port=$dbPort", "--user=$dbUser", "--password=$dbPass", "--protocol=tcp", "-N", "-B", "-e", $sql)
  $prev = $ErrorActionPreference; $ErrorActionPreference = "Continue"
  try { $out = & $exe @a 2>$null } finally { $ErrorActionPreference = $prev }
  return @{ code = $LASTEXITCODE; out = @($out) }
}

$runDirInfo = Get-RunDir
$runDir     = $runDirInfo.path
$pidFile    = Join-Path $runDir "quickstart.pid"
$logDir     = Join-Path $runDir "logs"
$ServerExe  = Join-Path $runDir "nexadmin-server.exe"
$MockExe    = Join-Path $runDir "mockmodel.exe"

function Read-State {
  if (-not (Test-Path $pidFile)) { return $null }
  try { return (Get-Content $pidFile -Raw | ConvertFrom-Json) } catch { return $null }
}
function Is-Alive($p) {
  if (-not $p) { return $false }
  return $null -ne (Get-Process -Id $p -ErrorAction SilentlyContinue)
}

# ===================== -Stop =====================
if ($Stop) {
  Head "停止"
  Say ("运行目录: " + $runDir + $(if ($runDirInfo.ignored) { '（已 gitignore）' } else { '（未 gitignore / 无 git -> 临时目录）' }))
  $st = Read-State
  if (-not $st) {
    Say "未发现本脚本启动的进程（无 PID 文件）。" Yellow
    exit 0
  }
  $stopped = @()
  foreach ($item in @(@("server", $st.serverPid), @("mock", $st.mockPid))) {
    $name = $item[0]; $thePid = $item[1]
    if ($thePid -and (Is-Alive $thePid)) {
      try { Stop-Process -Id $thePid -Force -ErrorAction Stop; $stopped += ($name + "(PID=" + $thePid + ")") }
      catch { Say ("  停止 " + $name + " 失败: " + $_.Exception.Message) Yellow }
    }
  }
  Remove-Item -LiteralPath $pidFile -ErrorAction SilentlyContinue
  if ($stopped.Count -gt 0) { Say ("已停止: " + ($stopped -join "、")) Green }
  else { Say "PID 文件中无存活进程，已清理 PID 文件。" Yellow }
  exit 0
}

# ===================== 幂等：已在运行？ =====================
$st = Read-State
if ($st -and (Is-Alive $st.serverPid)) {
  if (Wait-Health $Health 5) {
    Say ("已在运行（PID=" + $st.serverPid + "，端口=" + $st.port + "）。") Green
  } else {
    Say ("已在运行（PID=" + $st.serverPid + "，端口=" + $st.port + "，健康检查暂未通过；如需重启请先 -Stop）。") Yellow
  }
  Say ("  访问: " + $Base + "     API: " + $Api)
  Say  "  停止: pwsh -File internal/deploy/rag/tools/quickstart.ps1 -Stop"
  exit 0
}

# ===================== 1. 前置自检 =====================
Head "1/4 前置自检"
Say ("运行目录: " + $runDir + $(if ($runDirInfo.ignored) { '（已 gitignore，构建产物/日志可放心放这里）' } else { '（未 gitignore / 无 git -> 已退到临时目录）' }))

$mysqlExe = Find-Mysql
$dbOk = $false
if (-not $mysqlExe) {
  Say "[FAIL] 未找到 mysql 客户端：设 NEXRAG_MYSQL_EXE 或确保 mysql 在 PATH。" Red
} else {
  $r = Invoke-MySql $mysqlExe "SELECT 1;"
  if ($r.code -eq 0 -and ($r.out -match "1")) {
    $dbOk = $true
    Say ("[ok] MySQL 可连接（" + $dbHost + ":" + $dbPort + "）。") Green
    $wt = Invoke-MySql $mysqlExe "SHOW GLOBAL VARIABLES LIKE 'wait_timeout';"
    $wtv = 0
    if ($wt.code -eq 0 -and $wt.out.Count -gt 0) {
      $last = ($wt.out | Select-Object -Last 1) -as [string]
      if ($last -match "(\d+)\s*$") { $wtv = [int]$Matches[1] }
    }
    if ($wtv -gt 0 -and $wtv -lt 300) {
      Say ("[WARN] MySQL wait_timeout=" + $wtv + "s 偏小：空闲连接会被服务端关闭，框架连接池复用到死连接会偶发 500（invalid connection）。") Yellow
      Say  "       修法：mysql 里执行 SET GLOBAL wait_timeout=28800；或写进 my.ini 的 [mysqld] 段后重启 MySQL。" Yellow
    } elseif ($wtv -gt 0) {
      Say ("[ok] MySQL wait_timeout=" + $wtv + "s。") Green
    }
  } else {
    Say ("[FAIL] MySQL 连接失败（" + $dbHost + ":" + $dbPort + "）。") Red
  }
}
if (-not $dbOk) {
  Say "请先启动 MySQL（phpStudy 面板 -> MySQL 8.0.12 -> 启动），再重跑本脚本。" Red
  exit 2
}

$cfg = Join-Path $root "config\config.yaml"
if (Test-Path $cfg) { Say "[ok] 找到 config/config.yaml。" Green }
else { Say "[WARN] 未找到 config/config.yaml：将使用框架默认配置（数据库可能连不上）。本脚本不会替你创建它。" Yellow }

$busy = @()
if (Test-PortOpen $Port) { $busy += $Port }
if ($WithMock -and (Test-PortOpen $MockPort)) { $busy += $MockPort }
if ($busy.Count -gt 0) {
  foreach ($bp in $busy) { Say ("[FAIL] 端口 " + $bp + " 已被占用（可能有别的实例在跑，避免打架）。") Red }
  Say  '换个端口（如 -Port 18081）或先结束占用进程，再重试。' Red
  exit 3
}
Say ("[ok] 端口空闲: " + $Port + $(if ($WithMock) { " / " + $MockPort } else { "" }) + "。") Green

# ===================== 2. 构建 =====================
Head "2/4 构建"
[void][System.IO.Directory]::CreateDirectory($runDir)
[void][System.IO.Directory]::CreateDirectory($logDir)
if ($SkipBuild) {
  if (-not (Test-Path $ServerExe)) { Say ("[FAIL] -SkipBuild 但找不到 " + $ServerExe + "，请先不加 -SkipBuild 构建一次。") Red; exit 1 }
  if ($WithMock -and -not (Test-Path $MockExe)) { Say ("[FAIL] -SkipBuild 但找不到 " + $MockExe) Red; exit 1 }
  Say ("[skip] -SkipBuild：复用已有可执行文件。") Yellow
} else {
  Push-Location $root
  try {
    Say "构建 nexadmin-server ..."
    go build -o $ServerExe ./cmd/server
    if ($LASTEXITCODE -ne 0) { Say "[FAIL] go build ./cmd/server 失败。" Red; exit 1 }
    if ($WithMock) {
      Say "构建 mockmodel ..."
      go build -o $MockExe ./internal/deploy/rag/tools/mockmodel
      if ($LASTEXITCODE -ne 0) { Say "[FAIL] go build mockmodel 失败。" Red; exit 1 }
    }
  } finally { Pop-Location }
  Say "[ok] 构建完成。" Green
}

# ===================== 3. 启动 + 健康检查 =====================
Head "3/4 启动 + 健康检查"
$serverOut = Join-Path $logDir "server.out.log"
$serverErr = Join-Path $logDir "server.err.log"
$mockOut   = Join-Path $logDir "mock.out.log"
$mockErr   = Join-Path $logDir "mock.err.log"

$serverProc = $null
$mockProc   = $null
Start-Sleep -Milliseconds 300

$env:NEXADMIN_SERVER_PORT = "$Port"
try {
  $serverProc = Start-Process -FilePath $ServerExe -WorkingDirectory $root -WindowStyle Hidden -PassThru -RedirectStandardOutput $serverOut -RedirectStandardError $serverErr
} catch {
  Say ("[FAIL] 启动 nexadmin-server 失败：" + $_.Exception.Message) Red
  exit 4
}
Say ("server 启动中（PID=" + $serverProc.Id + "），日志: " + $logDir)

if ($WithMock) {
  try {
    $mockProc = Start-Process -FilePath $MockExe -WindowStyle Hidden -PassThru -ArgumentList '-addr', ("127.0.0.1:" + $MockPort), '-dim', '64' -RedirectStandardOutput $mockOut -RedirectStandardError $mockErr
    Say ("mockmodel 启动中（PID=" + $mockProc.Id + "）")
  } catch {
    Say ("[WARN] 启动 mockmodel 失败：" + $_.Exception.Message) Yellow
    $mockProc = $null
  }
}

$state = [ordered]@{
  serverPid = $serverProc.Id
  mockPid   = $(if ($mockProc) { $mockProc.Id } else { $null })
  port      = $Port
  mockPort  = $(if ($WithMock) { $MockPort } else { $null })
  startedAt = (Get-Date).ToString("o")
  runDir    = $runDir
}
[IO.File]::WriteAllText($pidFile, ($state | ConvertTo-Json), (New-Object System.Text.UTF8Encoding($false)))
Say ("PID 文件: " + $pidFile)

if (-not (Wait-Health $Health 40)) {
  Say ("[FAIL] 健康检查未通过：40s 内 " + $Health + " 未就绪。") Red
  Say "----- server.err.log 末尾 30 行 -----" Yellow
  if (Test-Path $serverErr) { Get-Content $serverErr -Tail 30 | ForEach-Object { Say ("  " + $_) DarkGray } }
  foreach ($proc in @($serverProc, $mockProc)) {
    if ($proc -and (Is-Alive $proc.Id)) { try { Stop-Process -Id $proc.Id -Force -ErrorAction Stop } catch {} }
  }
  Remove-Item -LiteralPath $pidFile -ErrorAction SilentlyContinue
  exit 4
}
Say "[ok] 健康检查通过。" Green

# ===================== 4. 开箱即用清单 =====================
Head "4/4 开箱即用清单"
$adminUser = "admin"; $adminPass = "Admin@12345"; $passNote = "框架默认值，可在后台/配置中修改"
if (Test-Path $cfg) {
  try {
    $txt = Get-Content $cfg -Raw
    if ($txt -match "(?im)^\s*(?:initial_password|admin_password|default_password)\s*:\s*['""]?([^'""\r\n#]+)") {
      $adminPass = $Matches[1].Trim(); $passNote = "读取自 config/config.yaml"
    }
    if ($txt -match "(?im)^\s*(?:initial_username|admin_user|default_user)\s*:\s*['""]?([^'""\r\n#]+)") {
      $adminUser = $Matches[1].Trim()
    }
  } catch {}
}

Say "访问入口：" White
Say ("  服务根:        " + $Base)
Say ("  API 前缀:      " + $Api)
Say ("  健康检查:      " + $Health)
if ($WithMock -and $mockProc) { Say ("  mock 模型服务:  " + $MockUrl + "  （后台「RAG 模型」把 embedding/rerank 的 baseUrl 指向 " + $MockUrl + "/v1）") }
Say "登录账号（超管）：" White
Say ("  " + $adminUser + " / " + $adminPass + "   （" + $passNote + "）")
Say "前端（另开一个终端）：" White
Say  "  cd web; npm install; npm run dev"
Say "日志与状态：" White
Say ("  日志目录: " + $logDir + "  （server/mock 的 .out.log / .err.log）")
Say ("  PID 文件: " + $pidFile)
Say "停止：" White
Say  "  pwsh -File internal/deploy/rag/tools/quickstart.ps1 -Stop"
Say "说明：" White
Say  "  首次启动会自动执行 migrations/（含 001~029）并在 sys_migration 表记录；默认 native 本地引擎，零外部依赖、无需 Docker。"
Say  "  引擎面如需 RAGFlow，见 internal/deploy/rag/README.md 的 docker compose 章节。"
Say ""
Say ("nexRag 已就绪 -> " + $Base) Green
exit 0