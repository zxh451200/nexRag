# contract-lifecycle.ps1 —— 文档生命周期「有效期 / 过期下架」检索闭环端到端契约
#   （真实后端 + 真实 MySQL；native 本地引擎，无需 Docker / 无需外部大模型）。
#
# 覆盖 internal/ragdoclive：文档 expire_at 非空且已过期 -> 三处检索出口（ragkb.Retrieve /
#   ragpipeline.retrieveFused / ragorch 知识检索节点）统一不再命中。本脚本端到端证明 ragkb.Retrieve 这一出口：
#   ① 建临时 KB -> 上传含唯一令牌的文档（native 同步解析为 done）-> 检索命中（chunks>0）；
#   ② PUT expireAt=过去 -> 同一令牌检索 0 命中（核心）；?expired=true 含、?expired=false 不含；
#   ③ PUT expireAt=未来 -> 检索恢复命中；列表过滤随之反转；
#   ④ 非法 expireAt 格式 400；匿名 / 未知库 / 缺 question 等边界。
# finally 删文档 + 删库并复查 0 残留（业务表 + 引擎表，mysql.exe 不可用时如实 Note 不判负）。
#
# 前置：① nexadmin-server 在 -BaseUrl（native 引擎，无需 Docker）；② 本机 MySQL（phpStudy 127.0.0.1:3306 库 nexrag）；
#   ③ 超管可登录。-MockUrl 仅为与其它契约保持一致的入参（native 纯关键词检索，当前不需要 embedding）。
# 用法：$env:NEXADMIN_SERVER_PORT='18086'; <起服务>; pwsh -File internal/deploy/rag/tools/contract-lifecycle.ps1
param(
  [string]$BaseUrl = "http://127.0.0.1:18080",
  [string]$MockUrl = "http://127.0.0.1:19090",
  [string]$User    = "admin",
  [string]$Pass    = "Admin@12345"
)
$ErrorActionPreference = "Stop"
$Api = $BaseUrl.TrimEnd("/") + "/api/v1"
$script:okN = 0; $script:badN = 0; $script:skipN = 0
function Ok($m){ $script:okN++; Write-Host ("  [PASS] " + $m) -ForegroundColor Green }
function Bad($m, $e){ $script:badN++; Write-Host ("  [FAIL] " + $m + " :: " + $e) -ForegroundColor Red }
function Note($m){ Write-Host ("  [note] " + $m) -ForegroundColor DarkGray }
function Skip($m){ $script:skipN++; Write-Host ("  [SKIP] " + $m) -ForegroundColor Yellow }
function Cnt($x){ if ($null -eq $x) { 0 } else { @($x).Count } }

$stamp    = Get-Date -Format "MMddHHmmss"
$kbName   = "lifecycle-kb-" + $stamp
$docTitle = "lifecycle-doc-" + $stamp
$token    = "nexlifetok" + $stamp
$unknownId = "999999999999999999"
$past   = "2000-01-01 00:00:00"
$future = "2099-01-01 00:00:00"
$contentText = "nexRag 文档生命周期契约正文。唯一令牌 " + $token + " 用于验证有效期与过期下架的检索闭环，改动到期时间后该文档应即时退出或恢复命中。"
$contentB64  = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($contentText))

$mysqlExe = if ($env:NEXRAG_MYSQL_EXE) { $env:NEXRAG_MYSQL_EXE }
  elseif (Test-Path 'D:\chengxu\phpstudy_pro\Extensions\MySQL8.0.12\bin\mysql.exe') { 'D:\chengxu\phpstudy_pro\Extensions\MySQL8.0.12\bin\mysql.exe' }
  else { (Get-Command mysql -ErrorAction SilentlyContinue).Source }

$H = $null
$kbId = $null; $docId = $null; $engineDatasetId = ""; $engineDocId = ""

function Get-W($u, $h){ Invoke-WebRequest -Uri ("$Api$u") -Method Get -Headers $h -SkipHttpErrorCheck -TimeoutSec 60 }
function Post-J($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-RestMethod -Uri ("$Api$u") -Method Post -Headers $h -Body $b -ContentType "application/json"
}
function Post-W($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-WebRequest -Uri ("$Api$u") -Method Post -Headers $h -Body $b -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 60
}
function Put-J($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-RestMethod -Uri ("$Api$u") -Method Put -Headers $h -Body $b -ContentType "application/json"
}
function Put-W($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-WebRequest -Uri ("$Api$u") -Method Put -Headers $h -Body $b -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 60
}
function Del-W($u, $h){ Invoke-WebRequest -Uri ("$Api$u") -Method Delete -Headers $h -SkipHttpErrorCheck -TimeoutSec 60 }

# 检索：不抛异常（500 也如实回报），返回 { Status; Data }。
function Ret($kb, $q, $h){
  $b = @{ question=$q; topK=5 } | ConvertTo-Json -Depth 8 -Compress
  $r = Invoke-WebRequest -Uri ("$Api/ragkbs/$kb/retrieve") -Method Post -Headers $h -Body $b -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 60
  $j = $null; try { $j = $r.Content | ConvertFrom-Json } catch {}
  [pscustomobject]@{ Status = [int]$r.StatusCode; Data = $j.data }
}
# 在分页列表里按 id 命中计数；非 200 返回 -1。
function In-List($u, $id, $h){
  $r = Get-W $u $h
  if ([int]$r.StatusCode -ne 200) { return -1 }
  $arr = ($r.Content | ConvertFrom-Json).data.list
  return @($arr | Where-Object { [string]$_.id -eq [string]$id }).Count
}
# 本机 mysql.exe 兜底查询（长选项；短选项会被 PowerShell 参数绑定拆坏）；不可用返回 $null。
function Sql-Exe(){
  if ($mysqlExe -and (Test-Path $mysqlExe)) { return $mysqlExe }
  $cmd = Get-Command mysql -ErrorAction SilentlyContinue
  if ($cmd) { return $cmd.Source }
  return $null
}
function Sql-Scalar($sql){
  $exe = Sql-Exe
  if (-not $exe) { return $null }
  $out = @(& $exe --host=127.0.0.1 --port=3306 --user=root --password=123456 --protocol=tcp nexrag -N -B -e $sql 2>$null)
  if ($LASTEXITCODE -ne 0) { return $null }
  if ($out.Count -eq 0) { return $null }
  return [int]($out[0].Trim())
}

try {
  $loginBody = @{ type="password"; username=$User; password=$Pass } | ConvertTo-Json -Compress
  $login = Invoke-RestMethod -Uri "$Api/auth/login" -Method Post -Body $loginBody -ContentType "application/json"
  if ($login.code -ne 0 -or -not $login.data.accessToken) { throw ("登录失败: " + ($login | ConvertTo-Json -Compress)) }
  $H = @{ Authorization = "Bearer " + $login.data.accessToken }
  Ok "login (超管)"

  Write-Host "[1] 建库 + 上传文档（native 同步解析）" -ForegroundColor Cyan
  $kb = Post-J "/ragkbs" @{ name=$kbName; description="lifecycle contract" } $H
  if ($kb.code -eq 0 -and $kb.data.id) { $kbId = [string]$kb.data.id; Ok ("建知识库 (" + $kbId + ")") }
  else { throw ("建库失败: " + ($kb | ConvertTo-Json -Compress)) }
  if ($kb.data.status -eq "ready") { Ok "知识库 status=ready（native 引擎已建 dataset）" } else { Bad "知识库 status 应 ready" ("status=" + $kb.data.status) }
  $engineDatasetId = [string]$kb.data.engineDatasetId
  if ($engineDatasetId) { Ok "知识库 engineDatasetId 非空" } else { Bad "知识库 engineDatasetId 应为非空" "" }

  $doc = Post-J "/ragdocs" @{ kbId=$kbId; title=$docTitle; filename="lifecycle.txt"; contentType="text/plain"; content=$contentB64 } $H
  if ($doc.code -eq 0 -and $doc.data.id) { $docId = [string]$doc.data.id; Ok ("上传文档 (" + $docId + ")") }
  else { throw ("上传失败: " + ($doc | ConvertTo-Json -Compress)) }
  if ($doc.data.status -eq "done") { Ok "文档 status=done（native 同步解析）" } else { Bad "文档 status 应 done" ("status=" + $doc.data.status) }
  if ([int]$doc.data.chunkCount -ge 1) { Ok ("文档 chunkCount=" + $doc.data.chunkCount) } else { Bad "文档 chunkCount 应 >=1" ("chunkCount=" + $doc.data.chunkCount) }
  $engineDocId = [string]$doc.data.engineDocId
  if ($engineDocId) { Ok "文档 engineDocId 非空" } else { Bad "文档 engineDocId 应为非空" "" }
  if ($null -eq $doc.data.expireAt) { Ok "文档 expireAt 初始为 null" } else { Bad "文档 expireAt 初始应为 null" ("expireAt=" + $doc.data.expireAt) }

  Write-Host "[2] 检索命中基线（令牌 = $token）" -ForegroundColor Cyan
  $r1 = Ret $kbId $token $H
  if ($r1.Status -eq 200 -and (Cnt $r1.Data) -ge 1) { Ok ("检索命中 (" + (Cnt $r1.Data) + " 段)") }
  else { Bad "检索应命中" ("status=" + $r1.Status + " hits=" + (Cnt $r1.Data)) }
  $tokHit = @($r1.Data | Where-Object { $_.content -and $_.content.Contains($token) }).Count
  if ($tokHit -ge 1) { Ok "命中分块含唯一令牌" } else { Bad "命中分块应含唯一令牌" ("tokenHits=" + $tokHit) }

  $anon = Invoke-WebRequest -Uri "$Api/ragkbs/$kbId/retrieve" -Method Post -Body "{}" -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 30
  if ([int]$anon.StatusCode -eq 401) { Ok "匿名 retrieve -> 401" } else { Bad "匿名 retrieve 应 401" ("status=" + $anon.StatusCode) }
  $retU = Post-W ("/ragkbs/" + $unknownId + "/retrieve") @{ question=$token } $H
  if ([int]$retU.StatusCode -eq 404) { Ok "未知知识库 retrieve -> 404" } else { Bad "未知知识库 retrieve 应 404" ("status=" + $retU.StatusCode) }
  $retQ = Post-W ("/ragkbs/" + $kbId + "/retrieve") @{ topK=5 } $H
  if ([int]$retQ.StatusCode -eq 400) { Ok "retrieve 缺 question -> 400" } else { Bad "retrieve 缺 question 应 400" ("status=" + $retQ.StatusCode) }

  Write-Host "[3] 过期下架（核心：expireAt=过去 -> 检索 0 命中）" -ForegroundColor Cyan
  $pu = Put-J ("/ragdocs/" + $docId) @{ kbId=$kbId; title=$docTitle; expireAt=$past } $H
  if ($pu.code -eq 0) { Ok ("PUT expireAt=过去 (" + $past + ")") } else { Bad "PUT expireAt=过去" ($pu | ConvertTo-Json -Compress) }
  if ($null -ne $pu.data.expireAt) { Ok "文档 expireAt 回显非空" } else { Bad "文档 expireAt 回显应非空" "" }

  $r2 = Ret $kbId $token $H
  if ($r2.Status -eq 200 -and (Cnt $r2.Data) -eq 0) { Ok "过期后检索 0 命中（核心：过期文档不再被检索命中）" }
  else { Bad "过期后检索应 0 命中" ("status=" + $r2.Status + " hits=" + (Cnt $r2.Data)) }

  $hTrue = In-List ("/ragdocs?kbId=" + $kbId + "&expired=true&page=1&pageSize=50") $docId $H
  if ($hTrue -eq 1) { Ok "?expired=true 含该文档" } else { Bad "?expired=true 应含该文档" ("hit=" + $hTrue) }
  $hFalse = In-List ("/ragdocs?kbId=" + $kbId + "&expired=false&page=1&pageSize=50") $docId $H
  if ($hFalse -eq 0) { Ok "?expired=false 不含该文档" } else { Bad "?expired=false 应不含该文档" ("hit=" + $hFalse) }

  Write-Host "[4] 改期未来（恢复命中）" -ForegroundColor Cyan
  $pu2 = Put-J ("/ragdocs/" + $docId) @{ kbId=$kbId; title=$docTitle; expireAt=$future } $H
  if ($pu2.code -eq 0) { Ok ("PUT expireAt=未来 (" + $future + ")") } else { Bad "PUT expireAt=未来" ($pu2 | ConvertTo-Json -Compress) }

  $r3 = Ret $kbId $token $H
  if ($r3.Status -eq 200 -and (Cnt $r3.Data) -ge 1) { Ok ("改期未来后检索恢复命中 (" + (Cnt $r3.Data) + " 段)") }
  else { Bad "改期未来后应重新命中" ("status=" + $r3.Status + " hits=" + (Cnt $r3.Data)) }

  $hTrue2 = In-List ("/ragdocs?kbId=" + $kbId + "&expired=true&page=1&pageSize=50") $docId $H
  if ($hTrue2 -eq 0) { Ok "改期未来后 ?expired=true 不含" } else { Bad "改期未来后 ?expired=true 应不含" ("hit=" + $hTrue2) }
  $hFalse2 = In-List ("/ragdocs?kbId=" + $kbId + "&expired=false&page=1&pageSize=50") $docId $H
  if ($hFalse2 -eq 1) { Ok "改期未来后 ?expired=false 含" } else { Bad "改期未来后 ?expired=false 应含" ("hit=" + $hFalse2) }

  Write-Host "[5] 非法 expireAt" -ForegroundColor Cyan
  $badPut = Put-W ("/ragdocs/" + $docId) @{ kbId=$kbId; title=$docTitle; expireAt="not-a-date" } $H
  if ([int]$badPut.StatusCode -eq 400) { Ok "非法 expireAt -> 400" } else { Bad "非法 expireAt 应 400" ("status=" + $badPut.StatusCode) }
}
catch { Bad "fatal" $_.Exception.Message }
finally {
  Write-Host "[6] 清理与复查" -ForegroundColor Cyan
  if (-not $H) { Note "未登录，跳过资源清理" }
  else {
    try {
      if ($docId) { Del-W ("/ragdocs/" + $docId) $H | Out-Null }
      if ($kbId)  { Del-W ("/ragkbs/"  + $kbId)  $H | Out-Null }

      $left = 0
      if ($docId) { if ([int](Get-W ("/ragdocs/" + $docId) $H).StatusCode -ne 404) { $left++ } }
      if ($kbId)  { if ([int](Get-W ("/ragkbs/"  + $kbId)  $H).StatusCode -ne 404) { $left++ } }
      if ($docId) { $dc = Sql-Scalar ("SELECT COUNT(*) FROM biz_rag_document WHERE id=" + $docId); if ($null -ne $dc -and $dc -ne 0) { $left++; Note ("biz_rag_document 残留=" + $dc) } }
      if ($kbId)  { $kc = Sql-Scalar ("SELECT COUNT(*) FROM biz_rag_kb WHERE id=" + $kbId);            if ($null -ne $kc -and $kc -ne 0) { $left++; Note ("biz_rag_kb 残留=" + $kc) } }
      $ec = Sql-Scalar ("SELECT COUNT(*) FROM biz_rag_engine_chunk WHERE content LIKE '%" + $token + "%'"); if ($null -ne $ec -and $ec -ne 0) { $left++; Note ("biz_rag_engine_chunk 残留=" + $ec) }
      if ($docId) { $ed = Sql-Scalar ("SELECT COUNT(*) FROM biz_rag_engine_document WHERE biz_doc_id='" + $docId + "'"); if ($null -ne $ed -and $ed -ne 0) { $left++; Note ("biz_rag_engine_document 残留=" + $ed) } }
      $es = Sql-Scalar ("SELECT COUNT(*) FROM biz_rag_engine_dataset WHERE name='" + $kbName + "'"); if ($null -ne $es -and $es -ne 0) { $left++; Note ("biz_rag_engine_dataset 残留=" + $es) }

      if ($left -eq 0) { Ok "cleanup (0 leftover)" } else { Bad "cleanup" ("仍有 " + $left + " 项残留") }
    } catch { Bad "cleanup" $_.Exception.Message }
  }
}

Write-Host ("`n== contract-lifecycle: PASS=" + $script:okN + " FAIL=" + $script:badN + " SKIP=" + $script:skipN + " ==")
if ($script:badN -gt 0) { exit 1 }