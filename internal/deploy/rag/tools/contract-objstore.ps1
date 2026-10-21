# contract-objstore.ps1 —— 文档「对象存储 + 分片上传」端到端契约
#   覆盖：POST /ragdocs/upload-init（400/404 边界）、PATCH /ragdocs/upload/:uploadId（分片追加 / 409 偏移冲突 / 400 缺偏移）、
#   HEAD（断点续传取偏移 / 404）、DELETE（幂等）、GET /ragdocs/:id/download（对象存储预签名或本地 blob 回源）、
#   GET /ragdocs/:id/blob，以及分片拼回后文档真正落库并被 native 引擎解析、可检索命中。
#   建议以 NEXRAG_OBJSTORE_KIND=local（+ NEXRAG_OBJSTORE_LOCAL_DIR）启动服务，才能验证 blob 落盘与下载回源；
#   未配置对象存储时本次仅降级为 Note（不判负）。
#
# 前置：① nexadmin-server 在 -BaseUrl（native 引擎，无需 Docker）；② 本机 MySQL（phpStudy 127.0.0.1:3306 库 nexrag）；
#   ③ 超管可登录。-MockUrl 仅为与其它契约保持一致的入参（native 纯关键词检索，不需要 embedding）。
# 用法：$env:NEXADMIN_SERVER_PORT='18086'; <起服务>; pwsh -File internal/deploy/rag/tools/contract-objstore.ps1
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
function HdrStr($h){ $v = [string]$h; if ($v) { return $v.Trim() } return "" }

$stamp    = Get-Date -Format "MMddHHmmss"
$kbName   = "objstore-kb-" + $stamp
$docTitle = "objstore-doc-" + $stamp
$fileName = "objstore-" + $stamp + ".txt"
$token    = "nexobjtok" + $stamp
$unknownId = "999999999999999999"

$bodyText = "nexRag 对象存储分片上传契约正文。唯一令牌 " + $token + "。分片上传应能拼回完整文件、送 native 引擎同步解析、随后可被检索命中，也可经 /download 回源取回原文件。"
$all      = [Text.Encoding]::UTF8.GetBytes($bodyText)
$total    = $all.Length
$cut      = [int][Math]::Floor($total / 2)
if ($cut -lt 1) { $cut = 1 }
$part1 = New-Object byte[] $cut
[Array]::Copy($all, 0, $part1, 0, $cut)
$part2 = New-Object byte[] ($total - $cut)
[Array]::Copy($all, $cut, $part2, 0, ($total - $cut))

$mysqlExe = if ($env:NEXRAG_MYSQL_EXE) { $env:NEXRAG_MYSQL_EXE }
  elseif (Test-Path 'D:\chengxu\phpstudy_pro\Extensions\MySQL8.0.12\bin\mysql.exe') { 'D:\chengxu\phpstudy_pro\Extensions\MySQL8.0.12\bin\mysql.exe' }
  else { (Get-Command mysql -ErrorAction SilentlyContinue).Source }

$H = $null
$kbId = $null; $docId = $null; $uploadId = $null; $storageKey = ""

function Get-W($u, $h){ Invoke-WebRequest -Uri ("$Api$u") -Method Get -Headers $h -SkipHttpErrorCheck -TimeoutSec 60 }
function Post-J($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-RestMethod -Uri ("$Api$u") -Method Post -Headers $h -Body $b -ContentType "application/json"
}
function Post-W($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-WebRequest -Uri ("$Api$u") -Method Post -Headers $h -Body $b -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 60
}
function Del-W($u, $h){ Invoke-WebRequest -Uri ("$Api$u") -Method Delete -Headers $h -SkipHttpErrorCheck -TimeoutSec 60 }
function Head-W($u, $h){ Invoke-WebRequest -Uri ("$Api$u") -Method Head -Headers $h -SkipHttpErrorCheck -TimeoutSec 60 }
# PATCH 分片（带 Upload-Offset 头）；$bytes 是原始字节。
function Patch-W($u, $bytes, $off, $h){
  $hd = $h.Clone(); $hd["Upload-Offset"] = [string]$off
  Invoke-WebRequest -Uri ("$Api$u") -Method Patch -Headers $hd -Body $bytes -ContentType "application/octet-stream" -SkipHttpErrorCheck -TimeoutSec 60
}
# PATCH 分片（不带 Upload-Offset 头，验证 400）。
function Patch-NoOff($u, $bytes, $h){
  Invoke-WebRequest -Uri ("$Api$u") -Method Patch -Headers $h -Body $bytes -ContentType "application/octet-stream" -SkipHttpErrorCheck -TimeoutSec 60
}
function Jbody($r){ $j = $null; try { $j = $r.Content | ConvertFrom-Json } catch {} return $j }

# 检索：不抛异常，返回 { Status; Data }。
function Ret($kb, $q, $h){
  $b = @{ question=$q; topK=5 } | ConvertTo-Json -Depth 8 -Compress
  $r = Invoke-WebRequest -Uri ("$Api/ragkbs/$kb/retrieve") -Method Post -Headers $h -Body $b -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 60
  $j = $null; try { $j = $r.Content | ConvertFrom-Json } catch {}
  [pscustomobject]@{ Status = [int]$r.StatusCode; Data = $j.data }
}
# 本机 mysql.exe 兜底查询（长选项）；不可用返回 $null。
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

  Write-Host "[1] upload-init 边界（缺 kbId / 非法 kbId / 未知 kbId）" -ForegroundColor Cyan
  $b1 = Post-W "/ragdocs/upload-init" @{ title=$docTitle; filename=$fileName; size=$total } $H
  if ([int]$b1.StatusCode -eq 400) { Ok "缺 kbId -> 400" } else { Bad "缺 kbId 应 400" ("status=" + $b1.StatusCode) }
  $b2 = Post-W "/ragdocs/upload-init" @{ kbId="not-an-id"; title=$docTitle; filename=$fileName; size=$total } $H
  if ([int]$b2.StatusCode -eq 400) { Ok "非法 kbId -> 400" } else { Bad "非法 kbId 应 400" ("status=" + $b2.StatusCode) }
  $b3 = Post-W "/ragdocs/upload-init" @{ kbId=$unknownId; title=$docTitle; filename=$fileName; size=$total } $H
  if ([int]$b3.StatusCode -eq 404) { Ok "未知 kbId -> 404" } else { Bad "未知 kbId 应 404" ("status=" + $b3.StatusCode) }
  $anon = Invoke-WebRequest -Uri "$Api/ragdocs/upload-init" -Method Post -Body "{}" -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 30
  if ([int]$anon.StatusCode -eq 401) { Ok "匿名 upload-init -> 401" } else { Bad "匿名 upload-init 应 401" ("status=" + $anon.StatusCode) }

  Write-Host "[2] 建库 + upload-init 成功" -ForegroundColor Cyan
  $kb = Post-J "/ragkbs" @{ name=$kbName; description="objstore contract" } $H
  if ($kb.code -eq 0 -and $kb.data.id) { $kbId = [string]$kb.data.id; Ok ("建知识库 (" + $kbId + ")") }
  else { throw ("建库失败: " + ($kb | ConvertTo-Json -Compress)) }
  $init = Post-J "/ragdocs/upload-init" @{ kbId=$kbId; title=$docTitle; filename=$fileName; contentType="text/plain"; size=$total } $H
  if ($init.code -eq 0 -and $init.data.uploadId) { $uploadId = [string]$init.data.uploadId; Ok ("upload-init (" + $uploadId + ")") }
  else { throw ("upload-init 失败: " + ($init | ConvertTo-Json -Compress)) }

  Write-Host "[3] HEAD 断点探测（初始偏移 0 / 总长 / 未知上传 404）" -ForegroundColor Cyan
  $h0 = Head-W ("/ragdocs/upload/" + $uploadId) $H
  if ([int]$h0.StatusCode -eq 200) { Ok "HEAD 已存在上传 -> 200" } else { Bad "HEAD 应 200" ("status=" + $h0.StatusCode) }
  $off0 = HdrStr $h0.Headers["Upload-Offset"]
  if ($off0 -eq "0") { Ok "HEAD Upload-Offset=0" } else { Bad "HEAD Upload-Offset 应 0" ("offset=" + $off0) }
  $len0 = HdrStr $h0.Headers["Upload-Length"]
  if ($len0 -eq [string]$total) { Ok ("HEAD Upload-Length=" + $len0) } else { Bad "HEAD Upload-Length 应 " ($len0) } 
  $hx = Head-W ("/ragdocs/upload/" + $unknownId) $H
  if ([int]$hx.StatusCode -eq 404) { Ok "HEAD 未知上传 -> 404" } else { Bad "HEAD 未知上传应 404" ("status=" + $hx.StatusCode) }

  Write-Host "[4] 分片续传（首片 / 缺偏移 400 / 偏移冲突 409）" -ForegroundColor Cyan
  $p1 = Patch-W ("/ragdocs/upload/" + $uploadId) $part1 0 $H
  $j1 = Jbody $p1
  if ([int]$p1.StatusCode -eq 200 -and $null -ne $j1 -and [int]$j1.data.offset -eq $cut) { Ok ("首片写入 offset=" + $j1.data.offset) }
  else { Bad "首片写入应 200 且 offset=$cut" ("status=" + $p1.StatusCode + " body=" + $p1.Content) }
  if ($null -ne $j1 -and $j1.data.done -eq $false) { Ok "首片后 done=false" } else { Bad "首片后 done 应 false" ("done=" + $j1.data.done) }

  $pNo = Patch-NoOff ("/ragdocs/upload/" + $uploadId) $part2 $H
  if ([int]$pNo.StatusCode -eq 400) { Ok "PATCH 缺 Upload-Offset -> 400" } else { Bad "PATCH 缺 Upload-Offset 应 400" ("status=" + $pNo.StatusCode) }

  $pBad = Patch-W ("/ragdocs/upload/" + $uploadId) $part2 0 $H
  if ([int]$pBad.StatusCode -eq 409) { Ok "PATCH 偏移冲突 -> 409" } else { Bad "PATCH 偏移冲突应 409" ("status=" + $pBad.StatusCode) }

  Write-Host "[5] 收尾分片（done=true + documentId）" -ForegroundColor Cyan
  $p2 = Patch-W ("/ragdocs/upload/" + $uploadId) $part2 $cut $H
  $j2 = Jbody $p2
  if ([int]$p2.StatusCode -eq 200 -and $null -ne $j2 -and $j2.data.done -eq $true) { Ok "末片写入 done=true" }
  else { Bad "末片写入应 done=true" ("status=" + $p2.StatusCode + " body=" + $p2.Content) }
  if ($null -ne $j2 -and $j2.data.documentId) { $docId = [string]$j2.data.documentId; Ok ("分片完成 -> 文档 (" + $docId + ")") }
  else { throw ("末片未返回 documentId: " + $p2.Content) }

  Write-Host "[6] 落库 + 检索命中（native 同步解析）" -ForegroundColor Cyan
  $gd = Get-W ("/ragdocs/" + $docId) $H
  $gj = Jbody $gd
  if ([int]$gd.StatusCode -eq 200) { Ok "文档详情 200" } else { Bad "文档详情应 200" ("status=" + $gd.StatusCode) }
  if ($null -ne $gj -and $gj.data.status -eq "done") { Ok "文档 status=done" } else { Bad "文档 status 应 done" ("status=" + $gj.data.status) }
  if ($null -ne $gj -and [int]$gj.data.chunkCount -ge 1) { Ok ("文档 chunkCount=" + $gj.data.chunkCount) } else { Bad "文档 chunkCount 应 >=1" ("chunkCount=" + $gj.data.chunkCount) }
  if ($null -ne $gj -and [int]$gj.data.size -eq $total) { Ok ("文档 size=" + $gj.data.size + "（分片拼回完整）") } else { Bad "文档 size 应等于分片总长" ("size=" + $gj.data.size + " want=" + $total) }

  if ($null -ne $gj) { $storageKey = [string]$gj.data.storageKey }
  if ($storageKey) { Ok ("文档 storageKey 非空（" + $storageKey + "）") } else { Note "文档 storageKey 为空（对象存储未生效？）" }
  $r1 = Ret $kbId $token $H
  if ($r1.Status -eq 200 -and (Cnt $r1.Data) -ge 1) { Ok ("检索命中 (" + (Cnt $r1.Data) + " 段)") } else { Bad "检索应命中" ("status=" + $r1.Status + " hits=" + (Cnt $r1.Data)) }
  $tokHit = @($r1.Data | Where-Object { $_.content -and $_.content.Contains($token) }).Count
  if ($tokHit -ge 1) { Ok "命中分块含唯一令牌" } else { Bad "命中分块应含唯一令牌" ("tokenHits=" + $tokHit) }

  Write-Host "[7] 下载（预签名或本地 blob 回源）" -ForegroundColor Cyan
  $dl = Get-W ("/ragdocs/" + $docId + "/download") $H
  if ([int]$dl.StatusCode -eq 200) {
    $dj = Jbody $dl
    if ($null -ne $dj -and $dj.data.url) {
      Ok ("download -> url (" + $dj.data.url + ")")
      $url = [string]$dj.data.url
      if ($url.StartsWith("/")) {
        $blob = Get-W ($url.Substring($url.IndexOf("/api/v1") + 7)) $H
        $raw = $blob.Content
        $text = if ($raw -is [byte[]]) { [Text.Encoding]::UTF8.GetString($raw) } else { [string]$raw }
        if ([int]$blob.StatusCode -eq 200 -and $text.Contains($token)) { Ok "blob 回源内容与原文一致（含唯一令牌）" }
        else { Bad "blob 回源内容应含唯一令牌" ("status=" + $blob.StatusCode + " bytes=" + @($raw).Length) }
      } else {
        Skip "url 为对象存储预签名地址（非本地 blob），不在此校验内容"
      }
    } else { Bad "download 应返回 url" $dl.Content }
  } elseif ([int]$dl.StatusCode -eq 404) {
    Skip "对象存储未配置：/download 无 blob（以 NEXRAG_OBJSTORE_KIND=local 启动可验证）"
  } else { Bad "download 应 200 或 404" ("status=" + $dl.StatusCode) }
  $dlU = Get-W ("/ragdocs/" + $unknownId + "/download") $H
  if ([int]$dlU.StatusCode -eq 404) { Ok "未知文档 download -> 404" } else { Bad "未知文档 download 应 404" ("status=" + $dlU.StatusCode) }

  Write-Host "[8] DELETE 幂等 + 未知上传" -ForegroundColor Cyan
  $d1 = Del-W ("/ragdocs/upload/" + $uploadId) $H
  if ([int]$d1.StatusCode -eq 200) { Ok "DELETE 上传 -> 200" } else { Bad "DELETE 上传应 200" ("status=" + $d1.StatusCode) }
  $d2 = Del-W ("/ragdocs/upload/" + $uploadId) $H
  if ([int]$d2.StatusCode -eq 200) { Ok "DELETE 再次 -> 200（幂等）" } else { Bad "DELETE 再次应 200" ("status=" + $d2.StatusCode) }
  $d3 = Del-W ("/ragdocs/upload/" + $unknownId) $H
  if ([int]$d3.StatusCode -eq 200) { Ok "DELETE 未知上传 -> 200（幂等）" } else { Bad "DELETE 未知上传应 200" ("status=" + $d3.StatusCode) }
}
catch { Bad "fatal" $_.Exception.Message }
finally {
  Write-Host "[9] 清理与复查" -ForegroundColor Cyan
  if (-not $H) { Note "未登录，跳过资源清理" }
  else {
    try {
      if ($uploadId) { Del-W ("/ragdocs/upload/" + $uploadId) $H | Out-Null }
      if ($docId) { Del-W ("/ragdocs/" + $docId) $H | Out-Null }
      if ($kbId)  { Del-W ("/ragkbs/"  + $kbId)  $H | Out-Null }

      $left = 0
      if ($docId) { if ([int](Get-W ("/ragdocs/" + $docId) $H).StatusCode -ne 404) { $left++ } }
      if ($kbId)  { if ([int](Get-W ("/ragkbs/"  + $kbId)  $H).StatusCode -ne 404) { $left++ } }
      if ($docId) { $dc = Sql-Scalar ("SELECT COUNT(*) FROM biz_rag_document WHERE id=" + $docId); if ($null -ne $dc -and $dc -ne 0) { $left++; Note ("biz_rag_document 残留=" + $dc) } }
      if ($kbId)  { $kc = Sql-Scalar ("SELECT COUNT(*) FROM biz_rag_kb WHERE id=" + $kbId);            if ($null -ne $kc -and $kc -ne 0) { $left++; Note ("biz_rag_kb 残留=" + $kc) } }
      $ec = Sql-Scalar ("SELECT COUNT(*) FROM biz_rag_engine_chunk WHERE content LIKE '%" + $token + "%'"); if ($null -ne $ec -and $ec -ne 0) { $left++; Note ("biz_rag_engine_chunk 残留=" + $ec) }

      # 删除贯通：文档删除后对象存储里的 blob 应一并消失（仅本地实现可直接校验文件）。
      if ($storageKey -and $env:NEXRAG_OBJSTORE_KIND -eq "local") {
        $dir = if ($env:NEXRAG_OBJSTORE_LOCAL_DIR) { $env:NEXRAG_OBJSTORE_LOCAL_DIR } else { "data/objects" }
        $fp = Join-Path $dir ($storageKey -replace "/", "\")
        if (-not (Test-Path $dir)) { Skip ("对象存储目录不存在，跳过 blob 清理断言: " + $dir) }
        elseif (Test-Path $fp) { Bad "删除贯通" ("文档已删但 blob 仍在: " + $fp) }
        else { Ok "删除文档后对象存储 blob 已清理（删除贯通）" }
      }
      if ($left -eq 0) { Ok "cleanup (0 leftover)" } else { Bad "cleanup" ("仍有 " + $left + " 项残留") }
    } catch { Bad "cleanup" $_.Exception.Message }
  }
}

Write-Host ("`n== contract-objstore: PASS=" + $script:okN + " FAIL=" + $script:badN + " SKIP=" + $script:skipN + " ==")
if ($script:badN -gt 0) { exit 1 }