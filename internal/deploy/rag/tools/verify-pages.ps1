# verify-pages.ps1 —— 前端逐页可视化联调编排（真实后端 + 真实 MySQL）。
# 做四件事：① 写一份仓库外临时 vite 配置（root 指向 web/，proxy -> ServerPort）② 起后端与 dev server
# ③ 调 verify-pages.mjs（playwright-core + 本机 Chrome）逐页截图并抓错 ④ 收尾停掉本次启动的进程。
# 前置：1) 已构建后端可执行文件（参数 ServerExe）2) 仓库外装有 playwright-core（参数 PlaywrightDir）。
# 用法示例：
#   pwsh -File internal/deploy/rag/tools/verify-pages.ps1 -ServerExe "$env:TEMP\nexadmin-server.exe" -PlaywrightDir "$env:TEMP\ragpw" -Chat
param(
  [string]$ServerExe = "$env:TEMP\nexadmin-server.exe",
  [int]$ServerPort = 18080,
  [int]$VitePort = 5173,
  [string]$PlaywrightDir = "$env:TEMP\ragpw",
  [string]$OutDir,
  [switch]$Chat,
  [switch]$Ui,
  [switch]$SkipServerStart,
  # 浏览器：chrome（默认，用 RAGV_CHROME 路径）/ edge（Playwright channel=msedge）/ firefox / webkit（需 playwright install）。
  [ValidateSet('chrome', 'edge', 'firefox', 'webkit')][string]$Browser = 'chrome',
  # 视觉基线：首次用 -UpdateBaseline 生成；之后自动逐页像素对比（超过阈值即失败）。
  [string]$BaselineDir,
  [switch]$UpdateBaseline,
  [double]$VisualThreshold = 0.01
)
$ErrorActionPreference = "Stop"
$toolsDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$repoRoot = (Resolve-Path (Join-Path $toolsDir "..\..\..\..")).Path
$webDir = Join-Path $repoRoot "web"
if (-not $OutDir) { $OutDir = Join-Path $repoRoot "data\rag-verify" }
$enc = New-Object System.Text.UTF8Encoding($false)

if (-not (Test-Path $PlaywrightDir)) { throw "找不到 playwright 目录 $PlaywrightDir（请先在其内 npm i playwright-core）" }
$pwCheck = Join-Path $PlaywrightDir "node_modules\playwright-core"
if (-not (Test-Path $pwCheck)) { throw "$PlaywrightDir 内没有 playwright-core（请执行 npm i playwright-core）" }

# ① 临时 vite 配置（不改 web/vite.config.ts）
$cfg = Join-Path $env:TEMP "ragvite.verify.config.mjs"
$cfgBody = @"
import path from 'node:path'
const WEB = '$($webDir -replace '\\','/')'
export default {
  root: WEB,
  envDir: WEB,
  esbuild: { jsx: 'automatic' },
  define: { __APP_VERSION__: JSON.stringify('dev') },
  resolve: { alias: { '@': path.resolve(WEB, 'src') } },
  optimizeDeps: { include: ['react', 'react-dom', 'react-dom/client', 'react/jsx-runtime'] },
  server: {
    host: '127.0.0.1',
    port: $VitePort,
    strictPort: true,
    proxy: { '/api': { target: 'http://127.0.0.1:$ServerPort', changeOrigin: true } },
  },
}
"@
[IO.File]::WriteAllText($cfg, $cfgBody, $enc)

# ② 起后端（若未在监听）
$startedServer = $false
$listening = Get-NetTCPConnection -State Listen -LocalPort $ServerPort -ErrorAction SilentlyContinue
if (-not $listening -and -not $SkipServerStart) {
  if (-not (Test-Path $ServerExe)) { throw "找不到后端可执行文件 $ServerExe（先 go build -o <path> ./cmd/server）" }
  $env:NEXADMIN_SERVER_PORT = "$ServerPort"
  Start-Process -FilePath $ServerExe -WorkingDirectory $repoRoot -WindowStyle Hidden `
    -RedirectStandardOutput (Join-Path $env:TEMP "ragv-verify.out.log") `
    -RedirectStandardError  (Join-Path $env:TEMP "ragv-verify.err.log")
  $startedServer = $true
  for ($i = 0; $i -lt 30; $i++) { Start-Sleep -Seconds 1; if ((Test-NetConnection 127.0.0.1 -Port $ServerPort -WarningAction SilentlyContinue).TcpTestSucceeded) { break } }
}
if (-not (Test-NetConnection 127.0.0.1 -Port $ServerPort -WarningAction SilentlyContinue).TcpTestSucceeded) { throw "后端 $ServerPort 未就绪" }
Write-Host ("[verify-pages] backend ready on " + $ServerPort)
# 登录前置体检：core/auth 对「同一用户名 / 同一 IP 连续失败 >= 3 次（15 分钟窗口）」强制图形验证码，
# 而 SPA 登录页没有验证码输入，这种情况下 UI 登录必然 400。这里先探一次并明确告警（不阻断执行），便于快速定位。
$probeUser = if ($env:RAGV_USER) { $env:RAGV_USER } else { "admin" }
$probePass = if ($env:RAGV_PASS) { $env:RAGV_PASS } else { "Admin@12345" }
try {
  $probeBody = (@{ type = "password"; username = $probeUser; password = $probePass } | ConvertTo-Json -Compress)
  $probeResp = Invoke-WebRequest -Uri ("http://127.0.0.1:$ServerPort/api/v1/auth/login") -Method Post -ContentType "application/json" -Body $probeBody -SkipHttpErrorCheck
  if ([int]$probeResp.StatusCode -eq 200) {
    Write-Host "[verify-pages] login probe ok"
  } else {
    $pj = $probeResp.Content | ConvertFrom-Json
    Write-Host ("[verify-pages] [WARN] login probe status=" + $probeResp.StatusCode + " reason=" + $pj.reason + " msg=" + $pj.message + " —— reason=CAPTCHA_REQUIRED 时说明本机 IP/账号已触发防爆破验证码（阈值 3 次 / 15 分钟，计数在内核内存里），UI 登录页不支持验证码，需重启后端或等待窗口过期。") -ForegroundColor Yellow
  }
} catch {
  Write-Host ("[verify-pages] [WARN] login probe 失败: " + $_.Exception.Message) -ForegroundColor Yellow
}

# 起 dev server
$startedVite = $false
if (-not (Get-NetTCPConnection -State Listen -LocalPort $VitePort -ErrorAction SilentlyContinue)) {
  $env:VITE_MOCK = "false"
  Start-Process -FilePath "npx.cmd" -ArgumentList "vite", "--config", $cfg -WorkingDirectory $webDir -WindowStyle Hidden `
    -RedirectStandardOutput (Join-Path $env:TEMP "ragv-vite.out.log") `
    -RedirectStandardError  (Join-Path $env:TEMP "ragv-vite.err.log")
  $startedVite = $true
  for ($i = 0; $i -lt 40; $i++) { Start-Sleep -Seconds 1; if ((Test-NetConnection 127.0.0.1 -Port $VitePort -WarningAction SilentlyContinue).TcpTestSucceeded) { break } }
}
if (-not (Test-NetConnection 127.0.0.1 -Port $VitePort -WarningAction SilentlyContinue).TcpTestSucceeded) { throw "dev server $VitePort 未就绪" }
Write-Host ("[verify-pages] vite ready on " + $VitePort)

# ③ 运行 playwright 脚本（复制到 playwright 目录运行，保证裸包名可解析）
$pwScript = Join-Path $PlaywrightDir "verify-pages.mjs"
Copy-Item (Join-Path $toolsDir "verify-pages.mjs") $pwScript -Force
$env:RAGV_BASE = "http://127.0.0.1:$VitePort"
$env:RAGV_OUT = $OutDir
$env:RAGV_BROWSER = $Browser
$env:RAGV_CHROME = if ($env:RAGV_CHROME) { $env:RAGV_CHROME } else { "C:\Program Files\Google\Chrome\Application\chrome.exe" }
if ($Chat) { $env:RAGV_CHAT = "1" }
if ($Ui) { $env:RAGV_UI = "1" }
Push-Location $PlaywrightDir
node $pwScript
$code = $LASTEXITCODE
Pop-Location

# ③b 视觉基线对比（可选）：-UpdateBaseline 生成；有基线时自动对比。
$baseline = if ($BaselineDir) { $BaselineDir } else { Join-Path $OutDir "baseline" }
if ($code -eq 0) {
  if ($UpdateBaseline) {
    New-Item -ItemType Directory -Force -Path $baseline | Out-Null
    Copy-Item (Join-Path $OutDir "*.png") $baseline -Force
    Write-Host ("[verify-pages] visual baseline updated -> " + $baseline)
  } elseif (Test-Path $baseline) {
    & (Join-Path $toolsDir "visual-diff.ps1") -BaselineDir $baseline -CurrentDir $OutDir -Threshold $VisualThreshold
    if ($LASTEXITCODE -ne 0) { $code = $LASTEXITCODE }
    Write-Host ("[verify-pages] visual diff checked against " + $baseline)
  } else {
    Write-Host ("[verify-pages] [note] 无视觉基线（" + $baseline + "）；首次请加 -UpdateBaseline 生成") -ForegroundColor Yellow
  }
}

# ④ 收尾
if ($startedVite) { foreach ($op in ((Get-NetTCPConnection -State Listen -LocalPort $VitePort -ErrorAction SilentlyContinue).OwningProcess | Select-Object -Unique)) { Stop-Process -Id $op -Force -ErrorAction SilentlyContinue } }
if ($startedServer) { Get-CimInstance Win32_Process -Filter "Name='nexadmin-server.exe'" | Where-Object { $_.CommandLine -like "*$ServerExe*" } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue } }
Write-Host ("[verify-pages] done, exit=" + $code + " 见 " + $OutDir)
exit $code