# contract-trace.ps1 —— R1 请求 ID 中间件端到端契约（真实后端 + 真实 MySQL）
# 覆盖：受保护业务路由的「透传 / 自动生成 / 非法值替换」与匿名 public 路由的透传。
# 用 HttpClient 而非 Invoke-WebRequest：PS5 / PS7 都能在 4xx 响应上读到响应头。
param(
    [string]$BaseUrl = 'http://127.0.0.1:18080',
    [string]$User = 'admin',
    [string]$Pass = 'Admin@12345'
)
$ErrorActionPreference = 'Stop'

$script:okCount = 0
$script:failCount = 0
function Check($name, $cond, $detail) {
    if ($cond) {
        $script:okCount++
        Write-Host ("  PASS " + $name)
    } else {
        $script:failCount++
        Write-Host ("  FAIL " + $name + " :: " + $detail) -ForegroundColor Red
    }
}

$client = [System.Net.Http.HttpClient]::new()
$client.Timeout = [TimeSpan]::FromSeconds(30)

function Send-Req($method, $path, $token, $reqID, $jsonBody) {
    $req = [System.Net.Http.HttpRequestMessage]::new([System.Net.Http.HttpMethod]::new($method), ($BaseUrl.TrimEnd('/') + $path))
    try {
        if ($token) { $req.Headers.Authorization = [System.Net.Http.Headers.AuthenticationHeaderValue]::new('Bearer', $token) }
        if ($reqID) { [void]$req.Headers.TryAddWithoutValidation('X-Request-Id', $reqID) }
        if ($null -ne $jsonBody) { $req.Content = [System.Net.Http.StringContent]::new($jsonBody, [Text.Encoding]::UTF8, 'application/json') }
        $resp = $client.SendAsync($req).GetAwaiter().GetResult()
        $body = $resp.Content.ReadAsStringAsync().GetAwaiter().GetResult()
        $id = ''
        try { $id = ($resp.Headers.GetValues('X-Request-Id') | Select-Object -First 1) } catch { $id = '' }
        return [pscustomobject]@{ Status = [int]$resp.StatusCode; ID = [string]$id; Body = $body }
    } finally { $req.Dispose() }
}

$loginJson = (@{ type = 'password'; username = $User; password = $Pass } | ConvertTo-Json -Compress)
$login = Send-Req 'POST' '/api/v1/auth/login' $null $null $loginJson
$token = ''
try { $token = ($login.Body | ConvertFrom-Json).data.accessToken } catch { $token = '' }
if (-not $token) { Write-Host ("登录失败: HTTP " + $login.Status + " " + $login.Body) -ForegroundColor Red; exit 1 }

# (1) 受保护路由：客户端传入的 ID 必须原样回写
$r1 = Send-Req 'GET' '/api/v1/ragkbs?page=1&pageSize=1' $token 'trace-e2e-abc.123' $null
Check 'protected echoes X-Request-Id' ($r1.ID -eq 'trace-e2e-abc.123') ("status=" + $r1.Status + " got=" + $r1.ID)

# (2) 受保护路由：未传时自动生成 32 位 hex
$r2 = Send-Req 'GET' '/api/v1/ragkbs?page=1&pageSize=1' $token $null $null
Check 'protected generates 32-char id' ($r2.ID.Length -eq 32) ("got=" + $r2.ID)

# (3) 非法 ID（含空格）必须被替换
$r3 = Send-Req 'GET' '/api/v1/ragkbs?page=1&pageSize=1' $token 'bad id with spaces' $null
Check 'invalid id replaced' ($r3.ID -ne 'bad id with spaces' -and $r3.ID.Length -eq 32) ("got=" + $r3.ID)

# (4) 匿名 public 路由：同样透传请求 ID（业务侧 d.Public 路由，4xx 也应带响应头）
$r4 = Send-Req 'GET' '/api/v1/ragchannels/0/callback/wecom?echostr=trace' $null 'trace-pub-456' $null
Check 'public echoes X-Request-Id' ($r4.ID -eq 'trace-pub-456') ("status=" + $r4.Status + " got=" + $r4.ID)

Write-Host ("contract-trace: PASS=" + $script:okCount + " FAIL=" + $script:failCount)
if ($script:failCount -gt 0) { exit 1 }
exit 0
