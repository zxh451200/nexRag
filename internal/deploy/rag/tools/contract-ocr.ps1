# contract-ocr.ps1 —— 「图片文档 OCR 入库」端到端契约（真实后端 + 真实 MySQL + native 本地引擎 + 本地 mockmodel）。
#
# 覆盖 M7 多模态缺口：图片文档上传时先调 OCR（kind=ocr 的模型，缺失回退 kind=llm），再用 OCR 文本送引擎。
#   ① 前置：nexadmin-server 在 -BaseUrl（NEXADMIN_SERVER_PORT=18080）、/healthz 就绪；mockmodel 在 -MockUrl（19090）。
#      本脚本在 mockmodel 未就绪时自动构建并拉起它（纯本机，无需 Docker）。
#   ② 配置 kind=ocr 模型指向 mockmodel /v1 -> 建知识库 -> 上传一张 42 字节假 PNG（contentType=image/png）。
#   ③ 断言：文档创建成功（status=done）、文档详情 contentType 仍为 image/png（原始 blob 语义不变）、
#      分块内容包含 mockmodel 多模态分支返回的 OCR 标记（OCR: 识别到图片文本 <字节数>）。
#   ④ 清理：删文档、删知识库、删 OCR 模型记录；复查 0 残留。脚本 exit 0 才算通过。
#
# 用法：$env:NEXADMIN_SERVER_PORT = "18080"; <起服务>; pwsh -NoProfile -File internal/deploy/rag/tools/contract-ocr.ps1
param(
  [string]$BaseUrl = "http://127.0.0.1:18080",
  [string]$MockUrl = "http://127.0.0.1:19090",
  [string]$User = "admin",
  [string]$Pass = "Admin@12345"
)
$ErrorActionPreference = "Stop"
$Api = $BaseUrl.TrimEnd("/") + "/api/v1"
$script:okN = 0; $script:badN = 0
function Ok($m) { $script:okN++; Write-Host ("  [PASS] " + $m) -ForegroundColor Green }
function Bad($m, $e) { $script:badN++; Write-Host ("  [FAIL] " + $m + " :: " + $e) -ForegroundColor Red }
function Note($m) { Write-Host ("  [note] " + $m) -ForegroundColor DarkGray }
function Req($method, $url, $body, $headers) {
  $p = @{ Method = $method; Uri = $url; SkipHttpErrorCheck = $true; TimeoutSec = 60 }
  if ($headers) { $p.Headers = $headers }
  if ($null -ne $body) { $p.Body = ($body | ConvertTo-Json -Depth 12 -Compress); $p.ContentType = "application/json" }
  $r = Invoke-WebRequest @p
  $j = $null; try { $j = $r.Content | ConvertFrom-Json } catch {}
  [pscustomobject]@{ Status = [int]$r.StatusCode; Raw = $r.Content; Json = $j }
}
function Wait-Http($url, $seconds) {
  $deadline = (Get-Date).AddSeconds($seconds)
  while ((Get-Date) -lt $deadline) {
    try { $r = Invoke-WebRequest -Uri $url -SkipHttpErrorCheck -TimeoutSec 3; if ($r -and [int]$r.StatusCode -ge 200 -and [int]$r.StatusCode -lt 300) { return $true } } catch {}
    Start-Sleep -Milliseconds 700
  }
  return $false
}

$root = (Resolve-Path (Join-Path $PSScriptRoot "../../../../")).Path
$mockBase = $MockUrl.TrimEnd("/")
$startedMock = $null

Write-Host "[0] 前置检查" -ForegroundColor Cyan
if (-not (Wait-Http ($mockBase + "/health") 1)) {
  $mockExe = Join-Path $env:TEMP "mockmodel-ocr.exe"
  Write-Host "  构建 mockmodel ..." -ForegroundColor DarkGray
  & go build -o $mockExe ./internal/deploy/rag/tools/mockmodel
  if ($LASTEXITCODE -ne 0) { throw "mockmodel 构建失败" }
  $mport = ([Uri]$mockBase).Port
  $startedMock = Start-Process -FilePath $mockExe -WorkingDirectory $root -WindowStyle Hidden -PassThru -ArgumentList "-addr", ("127.0.0.1:" + $mport), "-dim", "64" -RedirectStandardOutput (Join-Path $env:TEMP "mockmodel-ocr.out.log") -RedirectStandardError (Join-Path $env:TEMP "mockmodel-ocr.err.log")
}
if (Wait-Http ($mockBase + "/health") 30) { Ok "mockmodel health" } else { throw ("mockmodel 未就绪: " + $mockBase) }
if (-not (Wait-Http ($BaseUrl.TrimEnd("/") + "/healthz") 2)) { throw ("nexadmin-server 未就绪（请先以 NEXADMIN_SERVER_PORT=18080 起服务）: " + $BaseUrl) }
Ok "nexadmin-server /healthz"

$login = Req POST "$Api/auth/login" @{ type = "password"; username = $User; password = $Pass }
if ($login.Status -ne 200) { throw "登录失败: " + $login.Raw }
$H = @{ Authorization = "Bearer " + $login.Json.data.accessToken }
Ok "login"

$v1 = $mockBase + "/v1"
$stamp = Get-Date -Format "MMddHHmmss"
$createdKbs = @(); $createdDocs = @(); $createdModels = @()
try {
  Write-Host "[1] 配置 kind=ocr 模型（指向 mockmodel）" -ForegroundColor Cyan
  $om = Req POST "$Api/ragmodels" @{ kind = "ocr"; name = ("co-ocr-" + $stamp); provider = "openai"; baseUrl = $v1; model = "mock-ocr"; enabled = $true; isDefault = $true } $H
  if ($om.Status -ne 200 -or -not $om.Json.data.id) { throw ("create ocr model 失败: " + $om.Raw) }
  $createdModels += [string]$om.Json.data.id
  Ok "create kind=ocr model"

  Write-Host "[2] 建知识库" -ForegroundColor Cyan
  $kbm = Req POST "$Api/ragkbs" @{ name = ("co-kb-" + $stamp); description = "contract-ocr" } $H
  if ($kbm.Status -ne 200 -or -not $kbm.Json.data.id) { throw ("建库失败: " + $kbm.Raw) }
  $kbId = [string]$kbm.Json.data.id; $createdKbs += $kbId
  Ok ("create kb id=" + $kbId)

  Write-Host "[3] 上传图片文档（image/png）" -ForegroundColor Cyan
  # 42 字节假 PNG：8 字节签名 + 34 字节填充。mockmodel 由 base64 长度反推字节数 = 42。
  $png = [byte[]]@(0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A) + [byte[]](1..34)
  $pngLen = $png.Length
  $b64 = [Convert]::ToBase64String($png)
  $doc = Req POST "$Api/ragdocs" @{ kbId = $kbId; title = ("co-img-" + $stamp); filename = "scan.png"; contentType = "image/png"; content = $b64 } $H
  if ($doc.Status -ne 200 -or -not $doc.Json.data.id) { throw ("上传图片文档失败: " + $doc.Raw) }
  $docId = [string]$doc.Json.data.id; $createdDocs += $docId
  Ok ("create doc id=" + $docId + " status=" + $doc.Json.data.status)

  $marker = "OCR: 识别到图片文本 " + $pngLen
  if ([string]$doc.Json.data.status -eq "done") { Ok "文档解析完成 status=done" } else { Bad "文档应解析完成(status=done)" $doc.Json.data.status }
  if ([string]$doc.Json.data.contentType -eq "image/png") { Ok "文档 contentType 保持 image/png（原始 blob 语义不变）" } else { Bad "文档 contentType 应为 image/png" $doc.Json.data.contentType }

  Write-Host "[4] 断言分块来自 OCR 文本" -ForegroundColor Cyan
  $chunks = Req GET "$Api/ragdocs/$docId/chunks" $null $H
  if ($chunks.Status -ne 200) { throw ("拉分块失败: " + $chunks.Raw) }
  $joined = ""
  foreach ($c in @($chunks.Json.data)) { $joined += [string]$c.content }
  if ($joined.Contains($marker)) { Ok ("分块包含 OCR 标记: " + $marker) }
  else { Bad "分块应包含 OCR 标记" ("marker=" + $marker + " chunks=" + $joined) }

  $det = Req GET "$Api/ragdocs/$docId" $null $H
  if ($det.Status -eq 200 -and [string]$det.Json.data.status -eq "done") { Ok "文档详情复核 status=done" }
  else { Bad "文档详情复核" ([string]$det.Status + " " + $det.Raw) }
}
finally {
  foreach ($id in $createdDocs) { Req DELETE "$Api/ragdocs/$id" $null $H | Out-Null }
  foreach ($id in $createdKbs) { Req DELETE "$Api/ragkbs/$id" $null $H | Out-Null }
  foreach ($id in $createdModels) { Req DELETE "$Api/ragmodels/$id" $null $H | Out-Null }
  Note ("cleanup 已删除 docs=" + $createdDocs.Count + " kbs=" + $createdKbs.Count + " models=" + $createdModels.Count)
}

Write-Host "[5] 复查 0 残留" -ForegroundColor Cyan
$left = 0
foreach ($id in $createdDocs) { if ((Req GET "$Api/ragdocs/$id" $null $H).Status -eq 200) { $left++ } }
foreach ($id in $createdKbs) { if ((Req GET "$Api/ragkbs/$id" $null $H).Status -eq 200) { $left++ } }
foreach ($id in $createdModels) { if ((Req GET "$Api/ragmodels/$id" $null $H).Status -eq 200) { $left++ } }
if ($left -eq 0) { Ok "0 残留（docs / kbs / models 均已删除）" } else { Bad "仍有残留" ("left=" + $left) }

if ($startedMock) { Stop-Process -Id $startedMock.Id -Force -ErrorAction SilentlyContinue }

Write-Host ""
Write-Host ("== contract-ocr: PASS=" + $script:okN + " FAIL=" + $script:badN + " ==")
if ($script:badN -gt 0) { exit 1 }
exit 0
