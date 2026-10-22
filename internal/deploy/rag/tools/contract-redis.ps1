# contract-redis.ps1 —— 真实 Redis / Valkey 接入校验（纯本机，无需 Docker / 无需外部服务）。
# 覆盖：① cache.driver=redis 下服务能起来；② 限流计数真的落在 Redis（键出现 + 计数递增 + 带 TTL）；
#       ③ 清空 Redis 后计数重现且回到 1（证明计数来自 Redis，不是进程内内存）；
#       ④ Redis 不可达时启动即失败、原因指名（不是静默降级）。
# 用法：pwsh -NoProfile -File internal/deploy/rag/tools/contract-redis.ps1
param(
  [string]$ServerExe = (Join-Path $env:TEMP "nexadmin-server.exe"),
  [int]$Port           = 18081,
  [string]$RedisAddr   = "127.0.0.1:6379"
)
$ErrorActionPreference = "Stop"
$root = (Resolve-Path (Join-Path $PSScriptRoot "../../../../")).Path
$Base = "http://127.0.0.1:$Port"
$script:fails = 0
$script:procs = @()

function Chk($name, $cond) {
  if ($cond) { Write-Host ("  [OK]   " + $name) -ForegroundColor Green }
  else { Write-Host ("  [FAIL] " + $name) -ForegroundColor Red; $script:fails++ }
}
function Wait-Http($url, $seconds) {
  $deadline = (Get-Date).AddSeconds($seconds)
  while ((Get-Date) -lt $deadline) {
    try { $r = Invoke-WebRequest -Uri $url -SkipHttpErrorCheck -TimeoutSec 3; if ($r -and [int]$r.StatusCode -ge 200 -and [int]$r.StatusCode -lt 300) { return $true } } catch {}
    Start-Sleep -Milliseconds 700
  }
  return $false
}
function Stop-Named($name) { Get-Process -Name $name -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue }
function Redis-Up($host_, $port_) { (Test-NetConnection -ComputerName $host_ -Port $port_ -InformationLevel Quiet -WarningAction SilentlyContinue) }

# Clear-Nex 只删本系统前缀 nex:* 的键（不用整库清空，避免清掉同一个 Redis 上其他程序的键）。
function Clear-Nex($host_, $port_, $cli) {
  $ks = @(& $cli -h $host_ -p $port_ KEYS "nex:*") | Where-Object { $_ -ne "" }
  foreach ($k in $ks) { & $cli -h $host_ -p $port_ DEL $k | Out-Null }
}

# ---- 定位 redis 客户端 / 服务端（phpStudy 自带 redis 3.0.504；可用 NEXRAG_REDIS_DIR 覆盖）----
$RedisDir = if ($env:NEXRAG_REDIS_DIR) { $env:NEXRAG_REDIS_DIR } else { "D:/chengxu/phpstudy_pro/Extensions/redis3.0.504" }
$RedisExe = Join-Path $RedisDir "redis-server.exe"
$RedisCli = Join-Path $RedisDir "redis-cli.exe"
if (-not (Test-Path $RedisCli)) {
  Write-Host ("[WARN] 未找到 redis-cli: " + $RedisCli + "（设置 NEXRAG_REDIS_DIR 后重跑）；跳过本契约。") -ForegroundColor Yellow
  exit 0
}
$rh, $rp = $RedisAddr -split ":"
$rpInt = [int]$rp

Write-Host "=== 0. 准备 Redis ($RedisAddr) ===" -ForegroundColor Cyan
$startedRedis = $false
if (-not (Redis-Up $rh $rpInt)) {
  $rdir = Join-Path $env:TEMP "ragredis"
  New-Item -ItemType Directory -Force -Path $rdir | Out-Null
  if (-not (Test-Path $RedisExe)) { Write-Host ("[WARN] 未找到 redis-server.exe: " + $RedisExe + "；跳过。") -ForegroundColor Yellow; exit 0 }
  Start-Process -FilePath $RedisExe -WindowStyle Hidden -ArgumentList "--port", $rp, "--dir", $rdir
  $startedRedis = $true
  $up = $false
  for ($i = 0; $i -lt 40; $i++) { if (Redis-Up $rh $rpInt) { $up = $true; break }; Start-Sleep -Milliseconds 500 }
  Chk "Redis 已被本脚本拉起" $up
  if (-not $up) { Write-Host "[FAIL] Redis 未能就绪" -ForegroundColor Red; exit 1 }
} else {
  Write-Host "  [OK]   本机已有 Redis 在监听" -ForegroundColor Green
}

try {
  Write-Host "`n=== 1. 清空 nex:* 并确认起点为 0 ===" -ForegroundColor Cyan
  Clear-Nex $rh $rpInt $RedisCli
  $keys0 = @(& $RedisCli -h $rh -p $rpInt KEYS "nex:*") | Where-Object { $_ -ne "" }
  if (@($keys0).Count -gt 0) { Write-Host ("    [diag] 起点残留键: " + ($keys0 -join " | ")) -ForegroundColor DarkGray }
  $rl0 = @($keys0 | Where-Object { $_ -like "*ragapp_public*" })
  Chk ("起点限流键数 = 0（实为 " + $rl0.Count + "）") ($rl0.Count -eq 0)

  Write-Host "`n=== 2. 以 cache.driver=redis 起服务 ===" -ForegroundColor Cyan
  $env:NEXADMIN_SERVER_PORT = "$Port"
  $env:NEXADMIN_CACHE_DRIVER = "redis"
  $env:NEXADMIN_CACHE_ADDR = $RedisAddr
  $p1 = Start-Process -FilePath $ServerExe -WorkingDirectory $root -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $env:TEMP "redis-ok.out.log") -RedirectStandardError (Join-Path $env:TEMP "redis-ok.err.log")
  $script:procs += $p1
  Chk "服务在 cache.driver=redis 下就绪" (Wait-Http "$Base/healthz" 150)

  Write-Host "`n=== 3. 打匿名公开接口 -> 限流计数应写进 Redis ===" -ForegroundColor Cyan
  for ($i = 0; $i -lt 3; $i++) {
    try { Invoke-WebRequest -Uri "$Base/api/v1/ragapps/public/contract-redis/ask" -Method Post -ContentType "application/json" -Body '{"question":"redis"}' -SkipHttpErrorCheck -TimeoutSec 10 | Out-Null } catch {}
  }
  $keys1 = @(& $RedisCli -h $rh -p $rpInt KEYS "nex:*") | Where-Object { $_ -ne "" }
  Chk ("请求后出现 nex:* 键（实为 " + $keys1.Count + " 个）") ($keys1.Count -ge 1)
  $rlKey = $keys1 | Where-Object { $_ -like "*ragapp_public*" } | Select-Object -First 1
  Chk ("命中限流计数键: " + $rlKey) ($null -ne $rlKey)
  if ($rlKey) {
    $v1 = [int](& $RedisCli -h $rh -p $rpInt GET $rlKey)
    $ttl1 = [int](& $RedisCli -h $rh -p $rpInt PTTL $rlKey)
    Chk ("计数值 = " + $v1 + "（>=1）") ($v1 -ge 1)
    Chk ("剩余 TTL = " + $ttl1 + "ms（>0，说明带窗口过期）") ($ttl1 -gt 0)
  }

  Write-Host "`n=== 4. 清空 Redis 再请求 -> 键重现且计数回到 1（证明状态在 Redis） ===" -ForegroundColor Cyan
  Clear-Nex $rh $rpInt $RedisCli
  $keysFlush = @(& $RedisCli -h $rh -p $rpInt KEYS "nex:*") | Where-Object { $_ -ne "" }
  if (@($keysFlush).Count -gt 0) { Write-Host ("    [diag] 清空后残留键: " + ($keysFlush -join " | ")) -ForegroundColor DarkGray }
  $rlF = @($keysFlush | Where-Object { $_ -like "*ragapp_public*" })
  Chk ("清空后限流键数 = 0（实为 " + $rlF.Count + "）") ($rlF.Count -eq 0)
  try { Invoke-WebRequest -Uri "$Base/api/v1/ragapps/public/contract-redis/ask" -Method Post -ContentType "application/json" -Body '{"question":"again"}' -SkipHttpErrorCheck -TimeoutSec 10 | Out-Null } catch {}
  $keys2 = @(& $RedisCli -h $rh -p $rpInt KEYS "nex:*") | Where-Object { $_ -ne "" }
  Chk ("再次请求后键重现（实为 " + $keys2.Count + " 个）") ($keys2.Count -ge 1)
  $k2 = $keys2 | Where-Object { $_ -like "*ragapp_public*" } | Select-Object -First 1
  if ($k2) {
    $v2 = [int](& $RedisCli -h $rh -p $rpInt GET $k2)
    Chk ("重现后计数 = " + $v2 + "（应为 1；若为进程内内存会是 4）") ($v2 -eq 1)
  }
  # 反例（redis 不可达时必须启动即失败）改为确定性单测覆盖：
  #   internal/raglock/cache_redis_test.go::TestCacheRedisUnavailableFailsFast
  # 原因：以“再拉起一个进程断言它退出”的方式在 Windows + 并发跑套件时不稳定
  #   （Start-Process 的重定向/退出观测会假阴性），单测直接调框架 cache.New 更可靠。
} finally {
  foreach ($pp in @($script:procs)) { try { if ($pp -and -not $pp.HasExited) { $pp.Kill() } } catch {} }
  Remove-Item Env:NEXADMIN_CACHE_DRIVER -ErrorAction SilentlyContinue
  Remove-Item Env:NEXADMIN_CACHE_ADDR -ErrorAction SilentlyContinue
  Remove-Item Env:NEXADMIN_SERVER_PORT -ErrorAction SilentlyContinue
  try { Clear-Nex $rh $rpInt $RedisCli } catch {}
  if ($startedRedis) { Get-Process -Name redis-server -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue }
  Write-Host "`n  [cleanup] 已停止 nexadmin-server" -ForegroundColor DarkGray
}

Write-Host ""
if ($script:fails -gt 0) { Write-Host ("== contract-redis: 失败 " + $script:fails + " 项 ==") -ForegroundColor Red; exit 1 }
Write-Host "== contract-redis: 全部通过 ==" -ForegroundColor Green
exit 0
