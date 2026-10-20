# contract-app-model.ps1 —— ragapp（应用 / 发布 / 合规档案 / 灰度实验）+ ragmodel（模型 / embedding profile）控制面端到端契约。
# 真实后端 + 真实 MySQL。链路：
#   ① ragmodel：建模型（断言 apiKey 打码）-> 读 / 改 -> 连通性自检（需 mockmodel，未起则 SKIP）-> 缺 kind 负例 400；
#   ② ragmodel：embedding profile CRUD（断言 apiKey 打码且 PUT 保留原值）；
#   ③ ragapp：应用 CRUD + 非法 mode 负例 400；
#   ④ ragapp：发布（断言 token / 链接 / iframe / 脚本）-> 公开匿名问答 200 -> 取消发布后公开页 404；
#   ⑤ ragapp：合规档案 CRUD、灰度实验 CRUD + 非法 status 负例 400；
#   ⑥ 匿名请求 /ragapps 应 401；finally 清理全部资源并复查 0 残留。
# 前置：① nexadmin-server 在 -BaseUrl（本机建议 18080）；② 本机 MySQL 已配好。
# 用法：$env:NEXADMIN_SERVER_PORT='18080'; <起服务>; pwsh -File internal/deploy/rag/tools/contract-app-model.ps1
param(
  [string]$BaseUrl = "http://127.0.0.1:18080",
  [string]$MockUrl = "http://127.0.0.1:19090",
  [string]$User    = "admin",
  [string]$Pass    = "Admin@12345"
)
$ErrorActionPreference = "Stop"
$Api  = $BaseUrl.TrimEnd("/") + "/api/v1"
$Mock = $MockUrl.TrimEnd("/")
$script:okN = 0; $script:badN = 0; $script:skipN = 0
function Ok($m){ $script:okN++; Write-Host ("  [PASS] " + $m) -ForegroundColor Green }
function Bad($m, $e){ $script:badN++; Write-Host ("  [FAIL] " + $m + " :: " + $e) -ForegroundColor Red }
function Note($m){ Write-Host ("  [note] " + $m) -ForegroundColor DarkGray }
function Skip($m){ $script:skipN++; Write-Host ("  [SKIP] " + $m) -ForegroundColor Yellow }

$stamp = Get-Date -Format "MMddHHmmss"
$modelIds = New-Object System.Collections.ArrayList
$profileIds = New-Object System.Collections.ArrayList
$compIds = New-Object System.Collections.ArrayList
$abIds = New-Object System.Collections.ArrayList
$pubIds = New-Object System.Collections.ArrayList
$appIds = New-Object System.Collections.ArrayList
$mask = "********"

function Get-Json($u){ Invoke-RestMethod -Uri ("$Api$u") -Method Get -Headers $H }
function Get-Web($u){ Invoke-WebRequest -Uri ("$Api$u") -Method Get -Headers $H -SkipHttpErrorCheck -TimeoutSec 60 }
function Post-Json($u, $obj){
  $b = if ($null -eq $obj) { "{}" } else { $obj | ConvertTo-Json -Depth 8 -Compress }
  Invoke-RestMethod -Uri ("$Api$u") -Method Post -Headers $H -Body $b -ContentType "application/json"
}
function Put-Json($u, $obj){
  $b = if ($null -eq $obj) { "{}" } else { $obj | ConvertTo-Json -Depth 8 -Compress }
  Invoke-RestMethod -Uri ("$Api$u") -Method Put -Headers $H -Body $b -ContentType "application/json"
}
function Post-Raw($u, $obj){
  $b = if ($null -eq $obj) { "{}" } else { $obj | ConvertTo-Json -Depth 8 -Compress }
  Invoke-WebRequest -Uri ("$Api$u") -Method Post -Headers $H -Body $b -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 60
}
function Del-Web($u){ Invoke-WebRequest -Uri ("$Api$u") -Method Delete -Headers $H -SkipHttpErrorCheck -TimeoutSec 60 }

try {
  # ---- 登录 ----
  $loginBody = @{ type="password"; username=$User; password=$Pass } | ConvertTo-Json -Compress
  $login = Invoke-RestMethod -Uri "$Api/auth/login" -Method Post -Body $loginBody -ContentType "application/json"
  if ($login.code -ne 0 -or -not $login.data.accessToken) { throw ("登录失败: " + ($login | ConvertTo-Json -Compress)) }
  $H = @{ Authorization = "Bearer " + $login.data.accessToken }
  Ok "login"

  # mockmodel 存活探测（可选）
  $mockUp = $false
  try {
    $mh = Invoke-WebRequest -Uri "$Mock/health" -SkipHttpErrorCheck -TimeoutSec 5
    if ($mh.StatusCode -eq 200) { $mockUp = $true; Ok "mockmodel health" } else { Skip ("mockmodel health (status=" + $mh.StatusCode + ")") }
  } catch { Skip ("mockmodel health (未运行: " + $_.Exception.Message + ")") }

  # ================= ① ragmodel：模型 =================
  Write-Host "[1] ragmodel：模型 CRUD + 连通性自检" -ForegroundColor Cyan
  $m = Post-Json "/ragmodels" @{ kind="embedding"; name=("cam-model-" + $stamp); provider="mock"; model="mock-embed"; baseUrl=($Mock + "/v1"); apiKey="mock-key"; dimension=64; enabled=$true }
  if ($m.code -eq 0 -and $m.data.apiKey -eq $mask -and [int]$m.data.dimension -eq 64) {
    [void]$modelIds.Add($m.data.id)
    Ok ("建模型 (id=" + $m.data.id + ", apiKey=" + $m.data.apiKey + ", dim=" + $m.data.dimension + ")")
  } else {
    Bad "建模型" ("code=" + $m.code + " apiKey=" + $m.data.apiKey + " dim=" + $m.data.dimension + " msg=" + $m.message)
  }

  if ($modelIds.Count -ge 1) {
    $mid = $modelIds[0]
    $g = Get-Json ("/ragmodels/" + $mid)
    if ($g.code -eq 0 -and [string]$g.data.id -eq [string]$mid -and $g.data.apiKey -eq $mask) { Ok "读模型详情（apiKey 仍打码）" }
    else { Bad "读模型详情" ("code=" + $g.code + " apiKey=" + $g.data.apiKey) }

    if ($mockUp) {
      $t = Post-Json ("/ragmodels/" + $mid + "/test") $null
      if ($t.code -eq 0 -and $t.data.ok -eq $true) { Ok ("模型自检 ok (" + $t.data.latencyMs + "ms, kind=" + $t.data.kind + ")") }
      else { Bad "模型自检" ("code=" + $t.code + " ok=" + $t.data.ok + " msg=" + $t.data.message + " err=" + $t.message) }
    } else { Skip "模型自检（mockmodel 未运行）" }

    # apiKey 传打码值 -> 保持原值（不因为打码而把密钥清空）
    $u = Put-Json ("/ragmodels/" + $mid) @{ kind="embedding"; name=("cam-model-" + $stamp + "-u"); provider="mock"; model="mock-embed"; baseUrl=($Mock + "/v1"); apiKey=$mask; dimension=32; enabled=$false }
    if ($u.code -eq 0 -and [int]$u.data.dimension -eq 32 -and $u.data.enabled -eq $false -and $u.data.apiKey -eq $mask) {
      Ok "改模型（dim 64->32, enabled=false, apiKey 保留打码）"
    } else {
      Bad "改模型" ("code=" + $u.code + " dim=" + $u.data.dimension + " enabled=" + $u.data.enabled + " apiKey=" + $u.data.apiKey)
    }
  }

  $neg = Post-Raw "/ragmodels" @{ name="cam-no-kind" }
  if ([int]$neg.StatusCode -eq 400) { Ok "拒绝缺 kind 的模型 (400)" } else { Bad "拒绝缺 kind 的模型" ("status=" + $neg.StatusCode + " want 400") }

  # ================= ② ragmodel：embedding profile =================
  Write-Host "[2] ragmodel：embedding profile CRUD" -ForegroundColor Cyan
  $pf = Post-Json "/ragmodels/embedding-profiles" @{ name=("cam-profile-" + $stamp); provider="bge"; model="bge-m3"; dimension=1024; baseUrl=($Mock + "/v1"); apiKey="pf-key"; enabled=$true }
  if ($pf.code -eq 0 -and $pf.data.apiKey -eq $mask) {
    [void]$profileIds.Add($pf.data.id)
    Ok ("建 embedding profile (id=" + $pf.data.id + ", apiKey=" + $pf.data.apiKey + ")")
  } else { Bad "建 embedding profile" ("code=" + $pf.code + " apiKey=" + $pf.data.apiKey + " msg=" + $pf.message) }

  if ($profileIds.Count -ge 1) {
    $profId = $profileIds[0]
    $plist = Get-Json "/ragmodels/embedding-profiles"
    $found = @($plist.data | Where-Object { [string]$_.id -eq [string]$profId }).Count
    if ($plist.code -eq 0 -and $found -ge 1) { Ok "profile 列表可见" } else { Bad "profile 列表可见" ("code=" + $plist.code + " found=" + $found) }
    $pg = Get-Json ("/ragmodels/embedding-profiles/" + $profId)
    if ($pg.code -eq 0 -and [string]$pg.data.id -eq [string]$profId) { Ok "profile 详情可读" } else { Bad "profile 详情可读" ("code=" + $pg.code) }
    $pu = Put-Json ("/ragmodels/embedding-profiles/" + $profId) @{ name=("cam-profile-" + $stamp + "-u"); provider="bge"; model="bge-m3"; dimension=768; baseUrl=($Mock + "/v1"); apiKey=$mask; enabled=$true }
    if ($pu.code -eq 0 -and [int]$pu.data.dimension -eq 768 -and $pu.data.name -like "*-u" -and $pu.data.apiKey -eq $mask) {
      Ok "改 profile（dim 1024->768, 名称更新, apiKey 保留打码）"
    } else { Bad "改 profile" ("code=" + $pu.code + " dim=" + $pu.data.dimension + " name=" + $pu.data.name + " apiKey=" + $pu.data.apiKey) }
  }

  # ================= ③ ragapp：应用 =================
  Write-Host "[3] ragapp：应用 CRUD" -ForegroundColor Cyan
  $app = Post-Json "/ragapps" @{ name=("cam-app-" + $stamp); description="contract-app-model"; mode="simple"; topk=3; enabled=$true; greeting="你好" }
  if ($app.code -eq 0 -and $app.data.mode -eq "simple") {
    [void]$appIds.Add($app.data.id)
    Ok ("建应用 (id=" + $app.data.id + ", mode=" + $app.data.mode + ")")
  } else { Bad "建应用" ("code=" + $app.code + " mode=" + $app.data.mode + " msg=" + $app.message) }

  $appId = $null
  if ($appIds.Count -ge 1) {
    $appId = $appIds[0]
    $ag = Get-Json ("/ragapps/" + $appId)
    if ($ag.code -eq 0 -and [string]$ag.data.id -eq [string]$appId) { Ok "应用详情可读" } else { Bad "应用详情可读" ("code=" + $ag.code) }
    $al = Get-Json "/ragapps?page=1&pageSize=50"
    $afound = @($al.data.list | Where-Object { [string]$_.id -eq [string]$appId }).Count
    if ($al.code -eq 0 -and $afound -ge 1) { Ok "应用列表可见" } else { Bad "应用列表可见" ("code=" + $al.code + " found=" + $afound) }
    $au = Put-Json ("/ragapps/" + $appId) @{ name=("cam-app-" + $stamp + "-u"); description="contract-app-model"; mode="simple"; topk=5; enabled=$false; greeting="hi" }
    if ($au.code -eq 0 -and [int]$au.data.topk -eq 5 -and $au.data.enabled -eq $false) { Ok "改应用（topk 3->5, enabled=false）" } else { Bad "改应用" ("code=" + $au.code + " topk=" + $au.data.topk + " enabled=" + $au.data.enabled) }
  }
  $abneg = Post-Raw "/ragapps" @{ name="cam-bad-mode"; mode="nope" }
  if ([int]$abneg.StatusCode -eq 400) { Ok "拒绝非法 mode (400)" } else { Bad "拒绝非法 mode" ("status=" + $abneg.StatusCode + " want 400") }

  # ================= ④ ragapp：发布 + 公开匿名问答 =================
  Write-Host "[4] ragapp：发布 -> 公开匿名问答 -> 取消发布" -ForegroundColor Cyan
  $pub = $null
  if ($appId) {
    $pub = Post-Json ("/ragapps/" + $appId + "/publish") @{ channel="web" }
    if ($pub.code -eq 0 -and $pub.data.token -and $pub.data.url -and $pub.data.askUrl -and $pub.data.iframe -and $pub.data.script) {
      [void]$pubIds.Add($pub.data.id)
      Ok ("发布生成分享物 (token 长度=" + ([string]$pub.data.token).Length + ", channel=" + $pub.data.channel + ")")
      Note ("askUrl = " + $pub.data.askUrl)
    } else { Bad "发布生成分享物" ("code=" + $pub.code + " token=" + $pub.data.token + " url=" + $pub.data.url + " msg=" + $pub.message) }

    $plist = Get-Json ("/ragapps/" + $appId + "/publishes")
    $pfound = @($plist.data | Where-Object { [string]$_.id -eq [string]$pub.data.id }).Count
    if ($plist.code -eq 0 -and $pfound -ge 1) { Ok "发布记录列表可见" } else { Bad "发布记录列表可见" ("code=" + $plist.code + " found=" + $pfound) }
  }

  if ($pub -and $pub.data.askUrl) {
    # a) 应用处于停用（上一步改的 enabled=false）：公开页 / 问答应被拒 403
    $off = Invoke-WebRequest -Uri ([string]$pub.data.url) -SkipHttpErrorCheck -TimeoutSec 30
    if ([int]$off.StatusCode -eq 403) { Ok "应用停用时公开访问被拒 (403)" } else { Bad "应用停用时公开访问被拒" ("status=" + $off.StatusCode + " want 403") }

    # b) 重新启用后（公开访问前置）：公开问答 200
    $re = Put-Json ("/ragapps/" + $appId) @{ name=("cam-app-" + $stamp + "-u"); description="contract-app-model"; mode="simple"; topk=5; enabled=$true; greeting="hi" }
    if ($re.code -eq 0 -and $re.data.enabled -eq $true) { Ok "重新启用应用（公开访问前置）" } else { Bad "重新启用应用" ("code=" + $re.code + " enabled=" + $re.data.enabled) }

    $askBody = @{ question="报销流程是什么？" } | ConvertTo-Json -Compress
    try {
      $ans = Invoke-RestMethod -Uri ([string]$pub.data.askUrl) -Method Post -Body $askBody -ContentType "application/json" -TimeoutSec 60
      if ($ans.code -eq 0 -and $null -ne $ans.data.answer) {
        Ok ("公开匿名问答 200（答案长度=" + ([string]$ans.data.answer).Length + ", mode=" + $ans.data.mode + "）")
        if ($ans.data.aiLabel) { Ok ("AI 生成内容标识: " + $ans.data.aiLabel) } else { Note "本次公开问答未带 AI 标识（未配合规档案时属正常）" }
      } else { Bad "公开匿名问答" ("code=" + $ans.code + " msg=" + $ans.message) }
    } catch { Bad "公开匿名问答" $_.Exception.Message }

    # c) 公开页（匿名）应 200
    $page = Invoke-WebRequest -Uri ([string]$pub.data.url) -SkipHttpErrorCheck -TimeoutSec 30
    if ([int]$page.StatusCode -eq 200 -and [string]$page.Content -like "*<html*") { Ok "公开页 200（自包含 HTML）" } else { Bad "公开页" ("status=" + $page.StatusCode) }

    # d) 取消发布 -> 公开页应 404
    if ($pubIds.Count -ge 1) {
      $un = Del-Web ("/ragapps/publishes/" + $pubIds[0])
      if ([int]$un.StatusCode -eq 200) { Ok "取消发布 (200)" } else { Bad "取消发布" ("status=" + $un.StatusCode) }
      $page2 = Invoke-WebRequest -Uri ([string]$pub.data.url) -SkipHttpErrorCheck -TimeoutSec 30
      if ([int]$page2.StatusCode -eq 404) { Ok "取消发布后公开页失效 (404)" } else { Bad "取消发布后公开页失效" ("status=" + $page2.StatusCode + " want 404") }
      $pubIds.Clear()
    }
  }
  # ================= ⑤ ragapp：合规档案 + 灰度实验 =================
  Write-Host "[5] ragapp：合规档案 + 灰度实验" -ForegroundColor Cyan
  $cp = Post-Json "/ragapps/compliance" @{ name=("cam-compliance-" + $stamp); aiLabelEnabled=$true; labelText="本回答由 AI 生成，仅供参考"; watermark=$false; enabled=$true }
  if ($cp.code -eq 0 -and $cp.data.aiLabelEnabled -eq $true) {
    [void]$compIds.Add($cp.data.id)
    Ok ("建合规档案 (id=" + $cp.data.id + ", aiLabelEnabled=true)")
  } else { Bad "建合规档案" ("code=" + $cp.code + " msg=" + $cp.message) }
  if ($compIds.Count -ge 1) {
    $cid = $compIds[0]
    $cg = Get-Json ("/ragapps/compliance/" + $cid)
    if ($cg.code -eq 0 -and [string]$cg.data.id -eq [string]$cid) { Ok "合规档案详情可读" } else { Bad "合规档案详情可读" ("code=" + $cg.code) }
    $cl = Get-Json "/ragapps/compliance?page=1&pageSize=50"
    $cfound = @($cl.data.list | Where-Object { [string]$_.id -eq [string]$cid }).Count
    if ($cl.code -eq 0 -and $cfound -ge 1) { Ok "合规档案列表可见" } else { Bad "合规档案列表可见" ("code=" + $cl.code + " found=" + $cfound) }
    $cu = Put-Json ("/ragapps/compliance/" + $cid) @{ name=("cam-compliance-" + $stamp + "-u"); aiLabelEnabled=$true; labelText="AI 生成"; watermark=$true; enabled=$false }
    if ($cu.code -eq 0 -and $cu.data.watermark -eq $true -and $cu.data.enabled -eq $false) { Ok "改合规档案（watermark=true, enabled=false）" } else { Bad "改合规档案" ("code=" + $cu.code + " watermark=" + $cu.data.watermark) }
  }

  $ab = Post-Json "/ragapps/ab-tests" @{ name=("cam-ab-" + $stamp); appId=$appId; variantA="prompt-A"; variantB="prompt-B"; metric="faithfulness"; status="running" }
  if ($ab.code -eq 0 -and $ab.data.status -eq "running") {
    [void]$abIds.Add($ab.data.id)
    Ok ("建灰度实验 (id=" + $ab.data.id + ", status=running, metric=" + $ab.data.metric + ")")
  } else { Bad "建灰度实验" ("code=" + $ab.code + " status=" + $ab.data.status + " msg=" + $ab.message) }
  if ($abIds.Count -ge 1) {
    $bid = $abIds[0]
    $bg = Get-Json ("/ragapps/ab-tests/" + $bid)
    if ($bg.code -eq 0 -and [string]$bg.data.id -eq [string]$bid) { Ok "灰度实验详情可读" } else { Bad "灰度实验详情可读" ("code=" + $bg.code) }
    $bl = Get-Json "/ragapps/ab-tests?page=1&pageSize=50"
    $bfound = @($bl.data.list | Where-Object { [string]$_.id -eq [string]$bid }).Count
    if ($bl.code -eq 0 -and $bfound -ge 1) { Ok "灰度实验列表可见" } else { Bad "灰度实验列表可见" ("code=" + $bl.code + " found=" + $bfound) }
    $bu = Put-Json ("/ragapps/ab-tests/" + $bid) @{ name=("cam-ab-" + $stamp); appId=$appId; variantA="prompt-A"; variantB="prompt-B"; metric="faithfulness"; status="done"; result="B" }
    if ($bu.code -eq 0 -and $bu.data.status -eq "done" -and $bu.data.result -eq "B") { Ok "灰度实验结题（status=done, result=B）" } else { Bad "灰度实验结题" ("code=" + $bu.code + " status=" + $bu.data.status + " result=" + $bu.data.result) }
    $bneg = Post-Raw "/ragapps/ab-tests" @{ name="cam-ab-bad"; appId=$appId; status="nope" }
    if ([int]$bneg.StatusCode -eq 400) { Ok "拒绝非法实验状态 (400)" } else { Bad "拒绝非法实验状态" ("status=" + $bneg.StatusCode + " want 400") }
  }

  # ---- 匿名应被拒 ----
  try {
    Invoke-RestMethod -Uri "$Api/ragapps" -Method Get | Out-Null
    Bad "no token rejected" "未拒绝匿名请求"
  } catch { Ok "no token rejected (401)" }
}
catch {
  Bad "fatal" $_.Exception.Message
}
finally {
  Write-Host "[6] 清理与复查" -ForegroundColor Cyan
  try {
    foreach ($id in $pubIds) { Del-Web ("/ragapps/publishes/" + $id) | Out-Null }
    foreach ($id in $abIds) { Del-Web ("/ragapps/ab-tests/" + $id) | Out-Null }
    foreach ($id in $compIds) { Del-Web ("/ragapps/compliance/" + $id) | Out-Null }
    foreach ($id in $appIds) { Del-Web ("/ragapps/" + $id) | Out-Null }
    foreach ($id in $profileIds) { Del-Web ("/ragmodels/embedding-profiles/" + $id) | Out-Null }
    foreach ($id in $modelIds) { Del-Web ("/ragmodels/" + $id) | Out-Null }

    $left = 0
    foreach ($id in $abIds) { if ((Get-Web ("/ragapps/ab-tests/" + $id)).StatusCode -ne 404) { $left++ } }
    foreach ($id in $compIds) { if ((Get-Web ("/ragapps/compliance/" + $id)).StatusCode -ne 404) { $left++ } }
    foreach ($id in $appIds) { if ((Get-Web ("/ragapps/" + $id)).StatusCode -ne 404) { $left++ } }
    foreach ($id in $profileIds) { if ((Get-Web ("/ragmodels/embedding-profiles/" + $id)).StatusCode -ne 404) { $left++ } }
    foreach ($id in $modelIds) { if ((Get-Web ("/ragmodels/" + $id)).StatusCode -ne 404) { $left++ } }
    if ($left -eq 0) { Ok "cleanup (0 leftover)" } else { Bad "cleanup" ("仍有 " + $left + " 项残留") }
  } catch { Bad "cleanup" $_.Exception.Message }
}

Write-Host ("`n== contract-app-model: PASS=" + $script:okN + " FAIL=" + $script:badN + " SKIP=" + $script:skipN + " ==")
if ($script:badN -gt 0) { exit 1 }