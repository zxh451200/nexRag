# contract-objstore-s3.ps1 —— 「真实 S3 兼容端点」端到端契约（mockmodel path-style S3）
#   控制面以 NEXRAG_OBJSTORE_KIND=s3 指向 mockmodel 的 S3 端点，验证：
#   分片上传 -> 落对象存储(SigV4 PUT) -> 预签名下载 URL 直连取回原字节 ->
#   回源 /blob 一致 -> 删除文档 -> 对象存储 blob 消失（删除贯通）。
#   自己拉起第二个 nexadmin-server 实例（默认 18087），finally 只杀自己的 PID。
#
# 前置：① mockmodel 已在 -MockUrl（默认 http://127.0.0.1:19090）运行（本脚本不启动 mock）；
#   ② 本机 MySQL（config/config.yaml 已指向）；③ 超管可登录。
# 用法：pwsh -File internal/deploy/rag/tools/contract-objstore-s3.ps1 -ServerExe <nexadmin-server.exe> -MockUrl http://127.0.0.1:19090
param(
  [string]$ServerExe = "",
  [string]$MockUrl   = "http://127.0.0.1:19090",
  [int]$ServerPort   = 18087,
  [string]$User      = "admin",
  [string]$Pass      = "Admin@12345"
)
$ErrorActionPreference = "Stop"
$Mock = $MockUrl.TrimEnd("/")
$Base = "http://127.0.0.1:$ServerPort"
$Api  = $Base + "/api/v1"
$root = (Resolve-Path (Join-Path $PSScriptRoot "..\..\..\..")).Path

$script:okN = 0; $script:badN = 0; $script:skipN = 0
function Ok($m){ $script:okN++; Write-Host ("  [PASS] " + $m) -ForegroundColor Green }
function Bad($m, $e){ $script:badN++; Write-Host ("  [FAIL] " + $m + " :: " + $e) -ForegroundColor Red }
function Note($m){ Write-Host ("  [note] " + $m) -ForegroundColor DarkGray }
function Skip($m){ $script:skipN++; Write-Host ("  [SKIP] " + $m) -ForegroundColor Yellow }
function Cnt($x){ if ($null -eq $x) { 0 } else { @($x).Count } }

$bucket = "nexrag-objstore-s3"

# 环境变量：名字与 internal/ragstore/ragstore.go 的 FromEnv 完全一致；子进程（nexadmin-server）继承。
$env:NEXADMIN_SERVER_PORT          = "$ServerPort"
$env:NEXRAG_OBJSTORE_KIND          = "s3"
$env:NEXRAG_OBJSTORE_ENDPOINT      = $Mock
$env:NEXRAG_OBJSTORE_BUCKET        = $bucket
$env:NEXRAG_OBJSTORE_REGION        = "us-east-1"
$env:NEXRAG_OBJSTORE_ACCESS_KEY    = "nexs3access"
$env:NEXRAG_OBJSTORE_SECRET_KEY    = "nexs3secret"
$env:NEXRAG_OBJSTORE_ALLOW_PRIVATE = "true"

function Wait-Http($url, $seconds) {
  $deadline = (Get-Date).AddSeconds($seconds)
  while ((Get-Date) -lt $deadline) {
    try { $r = Invoke-WebRequest -Uri $url -SkipHttpErrorCheck -TimeoutSec 3; if ($r) { return $true } } catch {}
    Start-Sleep -Milliseconds 700
  }
  return $false
}

# ---- 控制面 API 辅助 ----
function Get-W($u, $h){ Invoke-WebRequest -Uri ("$Api$u") -Method Get -Headers $h -SkipHttpErrorCheck -TimeoutSec 60 }
function Post-J($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-RestMethod -Uri ("$Api$u") -Method Post -Headers $h -Body $b -ContentType "application/json"
}
function Del-W($u, $h){ Invoke-WebRequest -Uri ("$Api$u") -Method Delete -Headers $h -SkipHttpErrorCheck -TimeoutSec 60 }
function Patch-W($u, $bytes, $off, $h){
  $hd = $h.Clone(); $hd["Upload-Offset"] = [string]$off
  Invoke-WebRequest -Uri ("$Api$u") -Method Patch -Headers $hd -Body $bytes -ContentType "application/octet-stream" -SkipHttpErrorCheck -TimeoutSec 60
}
function Patch-NoOff($u, $bytes, $h){
  Invoke-WebRequest -Uri ("$Api$u") -Method Patch -Headers $h -Body $bytes -ContentType "application/octet-stream" -SkipHttpErrorCheck -TimeoutSec 60
}
function Jbody($r){ $j = $null; try { $j = $r.Content | ConvertFrom-Json } catch {} return $j }

# ---- mock S3 探针辅助 ----
function Mock-Reset(){ Invoke-RestMethod -Uri ($Mock + "/__s3/reset") -Method Post -TimeoutSec 30 | Out-Null }
function Mock-Json($u){ Invoke-RestMethod -Uri ($Mock + $u) -Method Get -TimeoutSec 30 }
function Get-RawW($url){ Invoke-WebRequest -Uri $url -SkipHttpErrorCheck -TimeoutSec 60 }
function RespB64($resp){
  $b = if ($resp.Content -is [byte[]]) { $resp.Content } else { [Text.Encoding]::UTF8.GetBytes([string]$resp.Content) }
  return [Convert]::ToBase64String([byte[]]$b)
}

$stamp    = Get-Date -Format "MMddHHmmss"
$kbName   = "objstore-s3-kb-" + $stamp
$docTitle = "objstore-s3-doc-" + $stamp
$fileName = "objstore-s3-" + $stamp + ".txt"
$token    = "nexs3tok" + $stamp
$unknownId = "999999999999999999"

$bodyText = "nexRag 真实 S3 对象存储契约正文。唯一令牌 " + $token + "。分片上传应经 SigV4 PUT 落到 path-style S3 端点，预签名下载 URL 可直连取回原字节，回源 blob 一致，删除文档后 blob 一并消失。"
$all   = [Text.Encoding]::UTF8.GetBytes($bodyText)
$total = $all.Length
$cut   = [int][Math]::Floor($total / 2)
if ($cut -lt 1) { $cut = 1 }
$part1 = New-Object byte[] $cut
[Array]::Copy($all, 0, $part1, 0, $cut)
$part2 = New-Object byte[] ($total - $cut)
[Array]::Copy($all, $cut, $part2, 0, ($total - $cut))
$b64All = [Convert]::ToBase64String($all)

$H = $null
$kbId = $null; $docId = $null; $uploadId = $null; $storageKey = ""
$sproc = $null

if (-not $ServerExe) { Write-Host "[FAIL] 必须提供 -ServerExe（nexadmin-server.exe 路径）" -ForegroundColor Red; exit 2 }
if (-not (Test-Path $ServerExe)) { Write-Host ("[FAIL] ServerExe 不存在: " + $ServerExe) -ForegroundColor Red; exit 2 }

try {
  Write-Host "[0] 启第二个 nexadmin-server ($Base)，objstore=s3 -> $Mock" -ForegroundColor Cyan
  $sproc = Start-Process -FilePath $ServerExe -WorkingDirectory $root -WindowStyle Hidden -PassThru `
      -RedirectStandardOutput (Join-Path $env:TEMP "contract-s3-server.out.log") `
      -RedirectStandardError  (Join-Path $env:TEMP "contract-s3-server.err.log")
  if (-not (Wait-Http "$Api/health" 45)) { throw ("nexadmin-server($ServerPort) 未就绪") }
  Ok ("server up ($Base)")

  Write-Host "[1] 重置 mock S3 状态 + 登录" -ForegroundColor Cyan
  Mock-Reset
  $snap0 = Mock-Json "/__s3/objects"
  if ([int]$snap0.count -eq 0) { Ok "__s3/reset -> count=0" } else { Bad "reset 后 objects 应为 0" ("count=" + $snap0.count) }

  $loginBody = @{ type="password"; username=$User; password=$Pass } | ConvertTo-Json -Compress
  $login = Invoke-RestMethod -Uri "$Api/auth/login" -Method Post -Body $loginBody -ContentType "application/json"
  if ($login.code -ne 0 -or -not $login.data.accessToken) { throw ("登录失败: " + ($login | ConvertTo-Json -Compress)) }
  $H = @{ Authorization = "Bearer " + $login.data.accessToken }
  Ok "login (超管)"

  Write-Host "[2] 建库 + upload-init" -ForegroundColor Cyan
  $kb = Post-J "/ragkbs" @{ name=$kbName; description="objstore-s3 contract" } $H
  if ($kb.code -eq 0 -and $kb.data.id) { $kbId = [string]$kb.data.id; Ok ("建知识库 (" + $kbId + ")") }
  else { throw ("建库失败: " + ($kb | ConvertTo-Json -Compress)) }
  $init = Post-J "/ragdocs/upload-init" @{ kbId=$kbId; title=$docTitle; filename=$fileName; contentType="text/plain"; size=$total } $H
  if ($init.code -eq 0 -and $init.data.uploadId) { $uploadId = [string]$init.data.uploadId; Ok ("upload-init (" + $uploadId + ")") }
  else { throw ("upload-init 失败: " + ($init | ConvertTo-Json -Compress)) }

  Write-Host "[3] 两片分片上传（首片 / 缺偏移 400 / 偏移冲突 409 / 末片 done）" -ForegroundColor Cyan
  $p1 = Patch-W ("/ragdocs/upload/" + $uploadId) $part1 0 $H
  $j1 = Jbody $p1
  if ([int]$p1.StatusCode -eq 200 -and $null -ne $j1 -and [int]$j1.data.offset -eq $cut) { Ok ("首片 offset=" + $j1.data.offset) }
  else { Bad "首片应 200 且 offset=$cut" ("status=" + $p1.StatusCode + " body=" + $p1.Content) }
  $pNo = Patch-NoOff ("/ragdocs/upload/" + $uploadId) $part2 $H
  if ([int]$pNo.StatusCode -eq 400) { Ok "PATCH 缺 Upload-Offset -> 400" } else { Bad "PATCH 缺偏移应 400" ("status=" + $pNo.StatusCode) }
  $pBad = Patch-W ("/ragdocs/upload/" + $uploadId) $part2 0 $H
  if ([int]$pBad.StatusCode -eq 409) { Ok "PATCH 偏移冲突 -> 409" } else { Bad "PATCH 偏移冲突应 409" ("status=" + $pBad.StatusCode) }
  $p2 = Patch-W ("/ragdocs/upload/" + $uploadId) $part2 $cut $H
  $j2 = Jbody $p2
  if ([int]$p2.StatusCode -eq 200 -and $null -ne $j2 -and $j2.data.done -eq $true) { Ok "末片 done=true" }
  else { Bad "末片应 done=true" ("status=" + $p2.StatusCode + " body=" + $p2.Content) }
  if ($null -ne $j2 -and $j2.data.documentId) { $docId = [string]$j2.data.documentId; Ok ("分片完成 -> 文档 (" + $docId + ")") }
  else { throw ("末片未返回 documentId: " + $p2.Content) }

  Write-Host "[4] 文档落库 + storageKey + 对象存储内确有该对象（SigV4 PUT 证据）" -ForegroundColor Cyan
  $gd = Get-W ("/ragdocs/" + $docId) $H
  $gj = Jbody $gd
  if ([int]$gd.StatusCode -eq 200) { Ok "文档详情 200" } else { Bad "文档详情应 200" ("status=" + $gd.StatusCode) }
  if ($null -ne $gj) { $storageKey = [string]$gj.data.storageKey }
  $wantKey = "ragdoc/" + $docId + "/v1.bin"
  if ($storageKey -eq $wantKey) { Ok ("storageKey=" + $storageKey) } else { Bad "storageKey 应为 $wantKey" ("got=" + $storageKey) }

  $objs = Mock-Json "/__s3/objects"
  $hit = @($objs.objects | Where-Object { $_.bucket -eq $bucket -and $_.key -eq $wantKey })
  if ((Cnt $hit) -eq 1) { Ok ("__s3/objects 含目标 key（size=" + $hit[0].size + "）") }
  else { Bad "对象存储应含目标 key" ("hits=" + (Cnt $hit) + " objs=" + ($objs.objects | ConvertTo-Json -Compress)) }
  if ((Cnt $hit) -eq 1 -and [int]$hit[0].size -eq $total) { Ok "对象 size 与原文一致" }
  else { Bad "对象 size 应 $total" ("size=" + $(if ((Cnt $hit) -eq 1) { $hit[0].size } else { "n/a" })) }

  $puts = Mock-Json "/__s3/requests?method=PUT"
  $signedPut = @($puts.requests | Where-Object { $_.path -like ("/" + $bucket + "/*") -and $_.hasAuth -eq $true })
  if ((Cnt $signedPut) -ge 1) { Ok ("控制面 PUT 带 SigV4 签名（" + (Cnt $signedPut) + " 条 hasAuth=true）") }
  else { Bad "控制面 PUT 应带 SigV4 签名头" ("signedPuts=" + (Cnt $signedPut)) }

  Write-Host "[5] 预签名下载 URL（直连取回原字节 + 404 负例）" -ForegroundColor Cyan
  $dl = Get-W ("/ragdocs/" + $docId + "/download") $H
  $dj = Jbody $dl
  if ([int]$dl.StatusCode -eq 200 -and $null -ne $dj -and $dj.data.url) { Ok ("download -> url (" + $dj.data.url + ")") }
  else { Bad "download 应 200 且含 url" ("status=" + $dl.StatusCode + " body=" + $dl.Content) }
  $url = [string]$dj.data.url
  if ($url.StartsWith($Mock + "/" + $bucket + "/")) { Ok "预签名 URL 指向 mock S3（path-style）" } else { Bad "预签名 URL 应指向 mock S3" ("url=" + $url) }
  if (($url -match "X-Amz-Signature=[0-9a-fA-F]{8,}") -and ($url -match "X-Amz-Expires=\d+")) { Ok "预签名 URL 含 X-Amz-Signature / X-Amz-Expires" } else { Bad "预签名 URL 应含签名参数" ("url=" + $url) }

  $raw = Get-RawW $url
  if ([int]$raw.StatusCode -eq 200 -and (RespB64 $raw) -eq $b64All) { Ok "预签名直连取回字节与原文逐字节相同" }
  else { Bad "预签名直连内容应逐字节相同" ("status=" + $raw.StatusCode) }

  if ($url.Contains("?")) {
    $qi = $url.IndexOf("?")
    $badUrl = $url.Substring(0, $qi).Replace("/v1.bin", "/missing-" + $stamp + ".bin") + $url.Substring($qi)
    $b4 = Get-RawW $badUrl
    if ([int]$b4.StatusCode -eq 404) { Ok "不存在 key 的预签名 GET -> 404" } else { Bad "不存在 key 应 404" ("status=" + $b4.StatusCode) }
  } else { Bad "预签名 URL 应含 query" $url }

  Write-Host "[6] 回源 /blob（控制面直读对象存储）" -ForegroundColor Cyan
  $blob = Get-W ("/ragdocs/" + $docId + "/blob") $H
  if ([int]$blob.StatusCode -eq 200 -and (RespB64 $blob) -eq $b64All) { Ok "blob 回源字节与原文逐字节相同" }
  else { Bad "blob 回源应 200 且逐字节相同" ("status=" + $blob.StatusCode) }

  Write-Host "[7] 删除文档 -> 对象存储 blob 消失（删除贯通）" -ForegroundColor Cyan
  $dd = Del-W ("/ragdocs/" + $docId) $H
  if ([int]$dd.StatusCode -eq 200) { Ok "DELETE 文档 -> 200" } else { Bad "DELETE 文档应 200" ("status=" + $dd.StatusCode) }
  Start-Sleep -Milliseconds 400
  $objs2 = Mock-Json "/__s3/objects"
  $leftOv = @($objs2.objects | Where-Object { $_.key -eq $wantKey })
  if ((Cnt $leftOv) -eq 0) { Ok "删除文档后对象存储该 key 已消失（删除贯通）" }
  else { Bad "删除贯通" ("blob 仍在: " + ($leftOv | ConvertTo-Json -Compress)) }
  $docId = $null
}
catch { Bad "fatal" $_.Exception.Message }
finally {
  Write-Host "[8] 清理" -ForegroundColor Cyan
  try {
    if ($H) {
      if ($uploadId) { Del-W ("/ragdocs/upload/" + $uploadId) $H | Out-Null }
      if ($docId)    { Del-W ("/ragdocs/" + $docId) $H | Out-Null }
      if ($kbId)     { Del-W ("/ragkbs/" + $kbId) $H | Out-Null }
      $rkm = Mock-Json "/__s3/objects"
      $rk = @($rkm.objects | Where-Object { $_.key -like "ragdoc/*" })
      if ((Cnt $rk) -eq 0) { Ok "清理后 mock 无遗留 ragdoc/* 对象" } else { Note ("mock 仍余 " + (Cnt $rk) + " 个 ragdoc/* 对象") }
    } else { Note "未登录，跳过 API 清理" }
  } catch { Bad "cleanup" $_.Exception.Message }
  if ($sproc -and -not $sproc.HasExited) {
    try { Stop-Process -Id $sproc.Id -Force -ErrorAction SilentlyContinue; Write-Host ("  [cleanup] 已停止自带 server PID=" + $sproc.Id) -ForegroundColor DarkGray } catch {}
  }
}

Write-Host ("`n== contract-objstore-s3: PASS=" + $script:okN + " FAIL=" + $script:badN + " SKIP=" + $script:skipN + " ==")
if ($script:badN -gt 0) { exit 1 }