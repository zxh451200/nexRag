# capacity.ps1 —— 轻量容量基线（纯本机，无需 Docker）：真实后端 + 真实 MySQL，量列表类只读接口的吞吐与延迟分位。
#
# 口径：先登录拿 JWT，再对若干只读接口按 -Total 次请求、-Concurrency 并发打，统计成功率与 p50/p95/p99。
# 说明：这是「路由 + 鉴权 + 租户裁剪 + DB + JSON 序列化」的基线，**不是检索/生成基准**（检索与 LLM 耗时取决于引擎与模型服务）。
# 报告写入 data/capacity/capacity-<时间戳>.json，便于对比不同机器/配置。
# 用法：$env:NEXADMIN_SERVER_PORT = "18080"; <起服务>; pwsh -NoProfile -File internal/deploy/rag/tools/capacity.ps1
param(
  [string]$BaseUrl = "http://127.0.0.1:18080",
  [string]$User = "admin",
  [string]$Pass = "Admin@12345",
  [int]$Total = 300,
  [int]$Concurrency = 30,
  [int]$Warmup = 5
)
$ErrorActionPreference = "Stop"
$Api = $BaseUrl.TrimEnd("/") + "/api/v1"

function Pct($sorted, $q) {
  if ($sorted.Count -eq 0) { return 0 }
  $i = [Math]::Ceiling($q * $sorted.Count) - 1
  if ($i -lt 0) { $i = 0 }
  if ($i -ge $sorted.Count) { $i = $sorted.Count - 1 }
  return [Math]::Round($sorted[$i], 1)
}

Write-Host "=== 登录 ===" -ForegroundColor Cyan
$loginBody = @{ type = "password"; username = $User; password = $Pass } | ConvertTo-Json -Compress
$login = Invoke-RestMethod -Uri "$Api/auth/login" -Method Post -Body $loginBody -ContentType "application/json"
if ($login.code -ne 0 -or -not $login.data.accessToken) { throw ("登录失败: " + ($login | ConvertTo-Json -Compress)) }
$Token = $login.data.accessToken
Write-Host ("  已登录: " + $User)

$endpoints = @(
  @{ name = "list_kbs";    method = "GET"; path = "/ragkbs?page=1&pageSize=20" },
  @{ name = "list_docs";   method = "GET"; path = "/ragdocs?page=1&pageSize=20" },
  @{ name = "ops_usage";   method = "GET"; path = "/ragops/usage" },
  @{ name = "eval_sets";   method = "GET"; path = "/ragops/eval-sets?page=1&pageSize=20" }
)

$report = [ordered]@{
  startedAt = (Get-Date).ToString("s")
  baseUrl   = $BaseUrl
  total     = $Total
  concurrency = $Concurrency
  endpoints = @()
}

foreach ($ep in $endpoints) {
  $url = $Api + $ep.path
  # 预热（首个请求要建连接池 / 首次 DB 查询缓存），不计入统计。
  for ($i = 0; $i -lt $Warmup; $i++) {
    try { Invoke-WebRequest -Uri $url -Method $ep.method -Headers @{ Authorization = "Bearer $Token" } -SkipHttpErrorCheck -TimeoutSec 30 | Out-Null } catch {}
  }
  $wall = [Diagnostics.Stopwatch]::StartNew()
  $res = 1..$Total | ForEach-Object -Parallel {
    $u = $using:url; $m = $using:ep.method; $t = $using:Token
    $c = [System.Net.Http.HttpClient]::new()
    $c.Timeout = [TimeSpan]::FromSeconds(30)
    $c.DefaultRequestHeaders.Authorization = [System.Net.Http.Headers.AuthenticationHeaderValue]::new("Bearer", $t)
    $sw = [Diagnostics.Stopwatch]::StartNew()
    $code = 0
    try {
      $req = [System.Net.Http.HttpRequestMessage]::new([System.Net.Http.HttpMethod]::new($m), $u)
      $resp = $c.Send($req)
      $code = [int]$resp.StatusCode
      $null = $resp.Content.ReadAsStringAsync().Result
      $resp.Dispose()
    } catch { $code = -1 }
    $sw.Stop()
    $c.Dispose()
    [pscustomobject]@{ code = $code; ms = $sw.Elapsed.TotalMilliseconds }
  } -ThrottleLimit $Concurrency
  $wall.Stop()

  $ok = @($res | Where-Object { $_.code -eq 200 }).Count
  $ms = @($res | ForEach-Object { $_.ms } | Sort-Object)
  $rps = [Math]::Round($Total / $wall.Elapsed.TotalSeconds, 1)
  $row = [ordered]@{
    name = $ep.name
    path = $ep.path
    requests = $Total
    ok = $ok
    okRate = [Math]::Round(100.0 * $ok / $Total, 1)
    rps = $rps
    wallSec = [Math]::Round($wall.Elapsed.TotalSeconds, 2)
    p50ms = (Pct $ms 0.50)
    p95ms = (Pct $ms 0.95)
    p99ms = (Pct $ms 0.99)
    maxMs = [Math]::Round(($ms | Select-Object -Last 1), 1)
  }
  $report.endpoints += $row
  Write-Host ("  " + $row.name.PadRight(12) + " ok=" + $row.ok + "/" + $row.requests + " (" + $row.okRate + "%)  " + $row.rps + " rps  p50=" + $row.p50ms + "ms p95=" + $row.p95ms + "ms p99=" + $row.p99ms + "ms")
}

$report.finishedAt = (Get-Date).ToString("s")
$root = (Resolve-Path (Join-Path $PSScriptRoot "../../../../")).Path
$dir = Join-Path $root "data/capacity"
New-Item -ItemType Directory -Force -Path $dir | Out-Null
$out = Join-Path $dir ("capacity-" + (Get-Date -Format "yyyyMMdd-HHmmss") + ".json")
($report | ConvertTo-Json -Depth 6) | Set-Content -Encoding utf8 $out
Write-Host ("`n报告: " + $out) -ForegroundColor Green
