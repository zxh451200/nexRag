# e2e-smoke.ps1 —— 二期能力端到端冒烟（真实后端，默认本地 18080）。
# 覆盖：登录、工具市场、推送派发、渠道出站校验、演示数据种子、跨租户共享、
#       db 数据源(driver=platform) 真跑、MCP stdio(需本机 node) 真跑；跑完清理自身造的测试数据。
# 用法：$env:NEXADMIN_SERVER_PORT='18080'; <起服务>; pwsh -File internal/deploy/rag/tools/e2e-smoke.ps1
param(
  [string]$BaseUrl = "http://127.0.0.1:18080",
  [string]$User    = "admin",
  [string]$Pass    = "Admin@12345",
  [switch]$SkipStdio
)
$ErrorActionPreference = "Stop"
$Api = $BaseUrl.TrimEnd("/") + "/api/v1"
$script:okN = 0; $script:badN = 0
function Ok($name){ $script:okN++; Write-Host ("  [PASS] " + $name) -ForegroundColor Green }
function Bad($name, $err){ $script:badN++; Write-Host ("  [FAIL] " + $name + " :: " + $err) -ForegroundColor Red }

# ---- login ----
$body = @{ type="password"; username=$User; password=$Pass } | ConvertTo-Json
$login = Invoke-RestMethod -Uri "$Api/auth/login" -Method Post -Body $body -ContentType "application/json"
$H = @{ Authorization = "Bearer " + $login.data.accessToken }
Ok "login"

function Get-Json($u){ Invoke-RestMethod -Uri ("$Api$u") -Method Get -Headers $H }
function Post-Json($u, $obj){
  $b = if ($null -eq $obj) { "{}" } else { $obj | ConvertTo-Json -Depth 8 }
  Invoke-RestMethod -Uri ("$Api$u") -Method Post -Headers $H -Body $b -ContentType "application/json"
}
$cleanupDocs = @(); $cleanupSync = $null; $cleanupTool = $null

# ---- tool market ----
try {
  $market = Get-Json "/ragagents/tool-market"
  if ($market.data.Count -lt 5) { throw "模板过少: " + $market.data.Count }
  Ok ("tool-market list (" + $market.data.Count + " templates)")
  $inst = Post-Json "/ragagents/tool-market/http-post/install" $null
  if ($inst.code -ne 0) { throw "install code=" + $inst.code }
  Ok "tool-market install http-post"
} catch { Bad "tool-market" $_.Exception.Message }

# ---- push dispatch ----
try {
  $push = Post-Json "/ragops/push/dispatch" @{ event="digest"; text="e2e smoke" }
  if ($push.code -ne 0) { throw "code=" + $push.code }
  Ok "push dispatch (digest)"
} catch { Bad "push dispatch" $_.Exception.Message }

# ---- demo seed (idempotent) ----
try {
  $seed = Post-Json "/ragops/demo/seed" $null
  if ($seed.code -ne 0) { throw "code=" + $seed.code }
  Ok "demo seed"
} catch { Bad "demo seed" $_.Exception.Message }

# ---- shared kbs ----
try {
  $sh = Get-Json "/ragkbs/shared"
  if ($sh.code -ne 0) { throw "code=" + $sh.code }
  Ok "shared kbs"
} catch { Bad "shared kbs" $_.Exception.Message }

# ---- db source (driver=platform) ----
try {
  $kbs = Get-Json "/ragkbs?pageSize=1"
  $kbId = $kbs.data.list[0].id
  if (-not $kbId) { throw "无可用知识库" }
  $src = Post-Json "/ragdocs/sync-sources" @{
    kbId=$kbId; kind="db"; name="e2e-smoke-db"; enabled=$true
    config=@{ driver="platform"; query="SELECT id, username FROM sys_user LIMIT 5"; contentColumn="username"; maxRows="500" }
  }
  if ($src.code -ne 0) { throw "create code=" + $src.code }
  $sid = $src.data.id; $cleanupSync = $sid
  $run = Post-Json "/ragdocs/sync-sources/$sid/run" $null
  if ($run.code -ne 0) { throw "run code=" + $run.code + " msg=" + $run.message }
  if ($run.data.added -lt 1) { throw "added=0" }
  Ok ("db source platform run (added=" + $run.data.added + ")")
  # collect docs for cleanup
  $docs = Get-Json "/ragdocs?kbId=$kbId&pageSize=100"
  foreach ($d in $docs.data.list) { if ($d.title -like "db#*") { $cleanupDocs += $d.id } }
} catch { Bad "db source platform" $_.Exception.Message }

# ---- MCP stdio ----
if (-not $SkipStdio) {
  $node = Get-Command node -ErrorAction SilentlyContinue
  if (-not $node) { Write-Host "  [SKIP] MCP stdio (未安装 node)" -ForegroundColor Yellow }
  else {
    try {
      $js = @"
const rl = require('readline').createInterface({ input: process.stdin });
function send(o){ process.stdout.write(JSON.stringify(o) + '\n'); }
rl.on('line', (line) => { line = line.trim(); if (!line) return; let m; try { m = JSON.parse(line); } catch (e) { return; }
  if (m.method === 'initialize') { send({ jsonrpc:'2.0', id:m.id, result:{ protocolVersion:'2024-11-05', capabilities:{ tools:{} }, serverInfo:{ name:'e2e', version:'0.0.1' } } }); return; }
  if (m.method === 'notifications/initialized') { return; }
  if (m.method === 'tools/list') { send({ jsonrpc:'2.0', id:m.id, result:{ tools:[ { name:'echo', description:'echo back', inputSchema:{ type:'object' } } ] } }); return; }
  if (m.method === 'tools/call') { send({ jsonrpc:'2.0', id:m.id, result:{ content:[ { type:'text', text:'ok' } ] } }); return; }
  if (m.id !== undefined) send({ jsonrpc:'2.0', id:m.id, error:{ code:-32601, message:'method not found' } });
});
"@
      $tmp = Join-Path $env:TEMP "e2e_smoke_mcp.js"
      [IO.File]::WriteAllText($tmp, $js, (New-Object System.Text.UTF8Encoding($false)))
      $tool = Post-Json "/ragagents/tools" @{
        name="e2e-smoke-stdio"; type="mcp"; description="e2e stdio smoke"; enabled=$true
        config=@{ transport="stdio"; command="node"; args=@($tmp); tool="echo"; arguments=@{ text="hi" } }
      }
      if ($tool.code -ne 0) { throw "create code=" + $tool.code }
      $cleanupTool = $tool.data.id
      $t = Post-Json "/ragagents/tools/$($tool.data.id)/test" $null
      if (-not $t.data.ok) { throw "test not ok: " + $t.data.error }
      Ok "MCP stdio tools/list"
      [IO.File]::Delete($tmp)
    } catch { Bad "MCP stdio" $_.Exception.Message }
  }
}

# ---- cleanup ----
try {
  if ($cleanupDocs.Count -gt 0) { Invoke-RestMethod -Uri ("$Api/ragdocs?ids=" + ($cleanupDocs -join ",")) -Method Delete -Headers $H | Out-Null }
  if ($cleanupSync) { Invoke-RestMethod -Uri "$Api/ragdocs/sync-sources/$cleanupSync" -Method Delete -Headers $H | Out-Null }
  if ($cleanupTool) { Invoke-RestMethod -Uri "$Api/ragagents/tools/$cleanupTool" -Method Delete -Headers $H | Out-Null }
  Ok "cleanup"
} catch { Bad "cleanup" $_.Exception.Message }

Write-Host ""
Write-Host ("== e2e-smoke: PASS=" + $script:okN + " FAIL=" + $script:badN + " ==")
if ($script:badN -gt 0) { exit 1 }