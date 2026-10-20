# loadtest.ps1 — 轻量容量压测：对某个接口并发打 N 次，输出成功率与延迟分位。
# 用法示例：
#   pwsh -File internal/deploy/rag/tools/loadtest.ps1 -Url http://127.0.0.1:18080/api/v1/ragops/eval-sets -Token <jwt> -Method GET -Total 200 -Concurrency 20
#   可选 -Body '{"question":"hi"}' 发 POST；-Method 默认 GET。
param(
  [Parameter(Mandatory=$true)][string]$Url,
  [string]$Token = "",
  [string]$Method = "GET",
  [string]$Body = "{}",
  [int]$Total = 200,
  [int]$Concurrency = 20
)
$ErrorActionPreference = "Stop"
$Method = $Method.ToUpper()
$wall = [Diagnostics.Stopwatch]::StartNew()
$res = 1..$Total | ForEach-Object -Parallel {
  $u = $using:Url; $m = $using:Method; $b = $using:Body; $t = $using:Token
  $c = [System.Net.Http.HttpClient]::new()
  try {
    $req = [System.Net.Http.HttpRequestMessage]::new([System.Net.Http.HttpMethod]::new($m), $u)
    if ($t) { $req.Headers.Authorization = [System.Net.Http.Headers.AuthenticationHeaderValue]::new("Bearer", $t) }
    if ($b -and $m -ne "GET") { $req.Content = [System.Net.Http.StringContent]::new($b, [Text.Encoding]::UTF8, "application/json") }
    $s = [Diagnostics.Stopwatch]::StartNew()
    $resp = $c.Send($req)
    $s.Stop()
    [pscustomobject]@{ ms = $s.Elapsed.TotalMilliseconds; code = [int]$resp.StatusCode }
  } catch {
    [pscustomobject]@{ ms = -1; code = 0 }
  } finally { $c.Dispose() }
} -ThrottleLimit $Concurrency
$wall.Stop()

$ok = @($res | Where-Object { $_.code -ge 200 -and $_.code -lt 300 })
$err = @($res | Where-Object { $_.code -eq 0 })
$bad = @($res | Where-Object { $_.code -ne 0 -and ($_.code -lt 200 -or $_.code -ge 300) })
$lat = @($ok | ForEach-Object { $_.ms } | Sort-Object)
function Pct($arr, $p) { if ($arr.Count -eq 0) { return 0 }; $i = [Math]::Min($arr.Count-1, [Math]::Floor($arr.Count * $p)); return [Math]::Round($arr[$i], 1) }
$avg = if ($lat.Count) { [Math]::Round(($lat | Measure-Object -Average).Average, 1) } else { 0 }
$rps = if ($wall.Elapsed.TotalSeconds -gt 0) { [Math]::Round($Total / $wall.Elapsed.TotalSeconds, 1) } else { 0 }
[pscustomobject]@{
  请求 = $Total; 并发 = $Concurrency; 成功2xx = $ok.Count; 业务错误 = $bad.Count; 网络失败 = $err.Count
  平均ms = $avg; p50 = Pct $lat 0.50; p95 = Pct $lat 0.95; p99 = Pct $lat 0.99; 总耗时s = [Math]::Round($wall.Elapsed.TotalSeconds, 2); RPS = $rps
} | Format-List