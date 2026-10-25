# contract-smtp.ps1 —— 真实 SMTP 邮件推送契约（凭据只从环境变量读取，未配置自动跳过）。
# 前置：后端以 NEXRAG_SMTP_HOST / PORT / USER / PASS / FROM 启动；目标邮箱用 -To 或 NEXRAG_SMTP_TEST_TO。
# 用法：pwsh -File internal/deploy/rag/tools/contract-smtp.ps1 [-BaseUrl http://127.0.0.1:18080] [-To you@example.com]
param(
    [string]$BaseUrl = 'http://127.0.0.1:18080',
    [string]$User = 'admin',
    [string]$Pass = 'Admin@12345',
    [string]$To = ''
)
$ErrorActionPreference = 'Stop'

if (-not $env:NEXRAG_SMTP_HOST) {
    Write-Host 'contract-smtp: SKIP（未设置 NEXRAG_SMTP_HOST）'
    exit 0
}
$target = if ($To) { $To } elseif ($env:NEXRAG_SMTP_TEST_TO) { $env:NEXRAG_SMTP_TEST_TO } else { $env:NEXRAG_SMTP_USER }
if (-not $target) { Write-Host 'contract-smtp: SKIP（未提供目标邮箱）'; exit 0 }

$script:ok = 0
$script:fail = 0
function Check($name, $cond, $detail = '') {
    if ($cond) { $script:ok++; Write-Host ('  PASS ' + $name) }
    else { $script:fail++; Write-Host ('  FAIL ' + $name + ' :: ' + $detail) -ForegroundColor Red }
}

$Api = $BaseUrl.TrimEnd('/') + '/api/v1'
$loginBody = @{ type = 'password'; username = $User; password = $Pass } | ConvertTo-Json -Compress
$login = Invoke-RestMethod -Uri "$Api/auth/login" -Method Post -Body ([Text.Encoding]::UTF8.GetBytes($loginBody)) -ContentType 'application/json'
Check 'login' ($login.code -eq 0 -and $login.data.accessToken) ($login | ConvertTo-Json -Compress)
$H = @{ Authorization = 'Bearer ' + $login.data.accessToken }

$subBody = @{ channel = 'email'; name = 'contract-smtp'; target = $target; event = ''; enabled = $true } | ConvertTo-Json -Compress
$sub = Invoke-RestMethod -Uri "$Api/ragops/push-subscriptions" -Method Post -Headers $H -Body $subBody -ContentType 'application/json'
$id = $sub.data.id
Check 'create email subscription' ($sub.code -eq 0 -and $id) ($sub | ConvertTo-Json -Compress)
try {
    $test = Invoke-RestMethod -Uri "$Api/ragops/push-subscriptions/$id/test" -Method Post -Headers $H
    Check 'email delivered' ($test.code -eq 0 -and $test.data.delivered -eq $true) ($test | ConvertTo-Json -Compress)
    Check 'smtp note' ($test.data.note -like '*SMTP*') ($test.data.note)
} finally {
    if ($id) { Invoke-RestMethod -Uri "$Api/ragops/push-subscriptions/$id" -Method Delete -Headers $H | Out-Null }
}

Write-Host ("contract-smtp: PASS=" + $script:ok + " FAIL=" + $script:fail)
if ($script:fail -gt 0) { exit 1 }
exit 0
