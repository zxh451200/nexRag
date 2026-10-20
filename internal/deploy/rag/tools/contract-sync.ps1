# contract-sync.ps1 —— 数据源同步契约自证（真实后端 + 真实 MySQL + 本地 mockmodel 假 SaaS 上游）。
# 覆盖 kind=confluence/jira/gitlab/gdrive/notion/sharepoint/feishu/s3 + dingtalk + s3(SigV4)：
#   建同步源 -> 跑同步（真实 HTTP 拉取 -> 变更检测 -> 摄入知识库）-> 断言文档落库 -> 清理并复查删净。
# 用法：$env:NEXADMIN_SERVER_PORT='18080'; <起服务>; <起 mockmodel>; pwsh -File internal/deploy/rag/tools/contract-sync.ps1
param(
  [string]$BaseUrl = "http://127.0.0.1:18080",
  [string]$MockUrl = "http://127.0.0.1:19090",
  [string]$User    = "admin",
  [string]$Pass    = "Admin@12345"
)
$ErrorActionPreference = "Stop"
$Api  = $BaseUrl.TrimEnd("/") + "/api/v1"
$Mock = $MockUrl.TrimEnd("/")
$script:okN = 0; $script:badN = 0
function Ok($name){ $script:okN++; Write-Host ("  [PASS] " + $name) -ForegroundColor Green }
function Bad($name, $err){ $script:badN++; Write-Host ("  [FAIL] " + $name + " :: " + $err) -ForegroundColor Red }

$body = @{ type="password"; username=$User; password=$Pass } | ConvertTo-Json
$login = Invoke-RestMethod -Uri "$Api/auth/login" -Method Post -Body $body -ContentType "application/json"
$H = @{ Authorization = "Bearer " + $login.data.accessToken }
Ok "login"

function Get-Json($u){ Invoke-RestMethod -Uri ("$Api$u") -Method Get -Headers $H }
function Post-Json($u, $obj){
  $b = if ($null -eq $obj) { "{}" } else { $obj | ConvertTo-Json -Depth 8 }
  Invoke-RestMethod -Uri ("$Api$u") -Method Post -Headers $H -Body $b -ContentType "application/json"
}

try {
  $health = Invoke-RestMethod -Uri "$Mock/health" -Method Get
  if (-not $health.ok) { throw "health not ok" }
  Ok "mockmodel health"
} catch {
  Bad "mockmodel health" $_.Exception.Message
  Write-Host ("== contract-sync: PASS=" + $script:okN + " FAIL=" + $script:badN + " ==")
  exit 1
}

$kbs = Get-Json "/ragkbs?pageSize=1"
$kbId = $kbs.data.list[0].id
if (-not $kbId) { Bad "kb" "无可用知识库"; Write-Host "== contract-sync: FAIL =="; exit 1 }

# 记录跑前文档，跑后只删本次新增的
$beforeIds = @{}
foreach ($d in (Get-Json "/ragdocs?kbId=$kbId&pageSize=200").data.list) { $beforeIds[$d.id] = 1 }

$srcIds = @()
$cases = @(
  @{ kind="confluence"; expect=2; cfg=@{ baseUrl="$Mock/mock/confluence"; spaceKey="MOCK"; token="t" } },
  @{ kind="jira";       expect=2; cfg=@{ baseUrl="$Mock/mock/jira"; jql="project = MOCK"; token="t" } },
  @{ kind="gitlab";     expect=1; cfg=@{ baseUrl="$Mock/mock/gitlab"; project="group/repo"; ref="main"; token="t" } },
  @{ kind="gdrive";     expect=1; cfg=@{ baseUrl="$Mock/mock/gdrive"; token="t" } },
  @{ kind="notion";     expect=1; cfg=@{ baseUrl="$Mock/mock/notion"; token="t" } },
  @{ kind="sharepoint"; expect=1; cfg=@{ baseUrl="$Mock/mock/graph"; siteId="mock-site"; token="t" } },
  @{ kind="feishu";     expect=1; cfg=@{ baseUrl="$Mock/mock/feishu"; appId="cli_mock"; appSecret="s"; docIds="doxmock" } },
  @{ kind="s3";         expect=1; cfg=@{ listUrl="$Mock/mock/s3/list"; objectUrlTemplate="$Mock/mock/s3/objects/{key}" } },
  @{ kind="dingtalk"; expect=2; cfg=@{ baseUrl="$Mock/mock/dingtalk"; appKey="k"; appSecret="s"; workspaceId="WS1"; exts=".md,.txt" }; check={ param($run) if ([int]$run.data.added -lt 2) { throw ("dingtalk added=" + $run.data.added + " want>=2") }; if ([int]$run.data.total -lt 2) { throw ("dingtalk total=" + $run.data.total + " want>=2") } } }
  @{ kind="s3"; label="s3-sigv4"; expect=2; cfg=@{ endpoint="$Mock/mock/s3sig"; region="us-east-1"; bucket="bucket"; accessKey="AKIDEXAMPLE"; secretKey="secret"; prefix="sig/"; exts=".md,.txt" }; check={ param($run) if ([int]$run.data.added -lt 2) { throw ("s3-sigv4 added=" + $run.data.added + " want>=2") } } }
)

$expectTotal = 0
foreach ($c in $cases) { $expectTotal += [int]$c.expect }
foreach ($c in $cases) {
  $kind = $c.kind
  $label = if ($c.ContainsKey("label")) { $c.label } else { $kind }
  try {
    $cfg = @{ allowPrivate = "true" }
    foreach ($k in $c.cfg.Keys) { $cfg[$k] = $c.cfg[$k] }
    $src = Post-Json "/ragdocs/sync-sources" @{ kbId=$kbId; kind=$kind; name="contract-sync-$label"; enabled=$true; config=$cfg }
    if ($src.code -ne 0) { throw ("create code=" + $src.code + " msg=" + $src.message) }
    $srcIds += $src.data.id
    $run = Post-Json "/ragdocs/sync-sources/$($src.data.id)/run" $null
    if ($run.code -ne 0) { throw ("run code=" + $run.code + " msg=" + $run.message) }
    $touched = [int]$run.data.added + [int]$run.data.updated
    if ($touched -lt $c.expect) { throw ("摄入不足 added=" + $run.data.added + " updated=" + $run.data.updated + " want>=" + $c.expect) }
    if ($c.ContainsKey("check")) { & $c.check $run }
    Ok ($label + " sync (added=" + $run.data.added + " updated=" + $run.data.updated + " total=" + $run.data.total + ")")
  } catch {
    Bad ($label + " sync") $_.Exception.Message
  }
}

$newIds = @()
try {
  foreach ($d in (Get-Json "/ragdocs?kbId=$kbId&pageSize=200").data.list) { if (-not $beforeIds.ContainsKey($d.id)) { $newIds += $d.id } }
  if ($newIds.Count -lt $expectTotal) { throw ("新增文档 " + $newIds.Count + " 篇，期望 >= $expectTotal") }
  Ok ("documents ingested (" + $newIds.Count + " new)")
} catch { Bad "documents ingested" $_.Exception.Message }

try {
  Invoke-RestMethod -Uri "$Api/ragdocs/sync-sources" -Method Get | Out-Null
  Bad "no token rejected" "未拒绝匿名请求"
} catch { Ok "no token rejected (401)" }

try {
  foreach ($sid in $srcIds) { Invoke-RestMethod -Uri "$Api/ragdocs/sync-sources/$sid" -Method Delete -Headers $H | Out-Null }
  if ($newIds.Count -gt 0) { Invoke-RestMethod -Uri ("$Api/ragdocs?ids=" + ($newIds -join ",")) -Method Delete -Headers $H | Out-Null }
  $left = 0
  foreach ($d in (Get-Json "/ragdocs?kbId=$kbId&pageSize=200").data.list) { if (-not $beforeIds.ContainsKey($d.id)) { $left++ } }
  if ($left -ne 0) { throw ("仍有 " + $left + " 篇残留文档") }
  Ok "cleanup (0 leftover)"
} catch { Bad "cleanup" $_.Exception.Message }

Write-Host ""
Write-Host ("== contract-sync: PASS=" + $script:okN + " FAIL=" + $script:badN + " ==")
if ($script:badN -gt 0) { exit 1 }