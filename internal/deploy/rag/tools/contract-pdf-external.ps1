# contract-pdf-external.ps1 —— 可插拔外部解码器（JBIG2/JPX）与外部 OCR 框（扫描版面）契约。
# 用本仓库的 fakecodec / fakeocr 作为外部命令，真实验证钩子协议；不需要 Docker/真实解码器。
param(
  [string]$ServerExe = (Join-Path $env:TEMP "nexadmin-server.exe"),
  [int]$ServerPort = 18085,
  [string]$MockUrl = "http://127.0.0.1:19090",
  [string]$User = "admin",
  [string]$Pass = "Admin@12345"
)
$ErrorActionPreference = "Stop"
$root = (Resolve-Path (Join-Path $PSScriptRoot "../../../../")).Path
$Base = "http://127.0.0.1:$ServerPort"
$Api = "$Base/api/v1"
$script:ok = 0
$script:fail = 0
function Ok($n) { $script:ok++; Write-Host ("  [PASS] " + $n) -ForegroundColor Green }
function Bad($n, $d = "") { $script:fail++; Write-Host ("  [FAIL] " + $n + " :: " + $d) -ForegroundColor Red }
function Wait-Http($url, $sec) {
  $end = (Get-Date).AddSeconds($sec)
  while ((Get-Date) -lt $end) {
    try { $r = Invoke-WebRequest -Uri $url -SkipHttpErrorCheck -TimeoutSec 3; if ($r.StatusCode -ge 200 -and $r.StatusCode -lt 300) { return $true } } catch {}
    Start-Sleep -Milliseconds 500
  }
  return $false
}
function J($method, $path, $body, $h) {
  $p = @{ Method = $method; Uri = "$Api$path"; Headers = $h; ContentType = "application/json" }
  if ($null -ne $body) { $p.Body = ($body | ConvertTo-Json -Compress -Depth 8) }
  return Invoke-RestMethod @p
}
function PdfStream([string]$dict, [byte[]]$raw) {
  $fixed = $dict -replace '/Length\s+\d+', ('/Length ' + $raw.Length)
  $head = [Text.Encoding]::Latin1.GetBytes("%PDF-1.4`n1 0 obj`n$fixed`nstream`n")
  $tail = [Text.Encoding]::Latin1.GetBytes("`nendstream`nendobj`n%%EOF`n")
  return [byte[]]($head + $raw + $tail)
}
function PdfDict([string]$filter) {
  return "<< /Type /XObject /Subtype /Image /Width 400 /Height 400 /ColorSpace /DeviceGray /BitsPerComponent 1 /Filter /$filter /Length 0 >>"
}

# 构建假外部命令
$codec = Join-Path $env:TEMP "nexrag-fakecodec.exe"
$fakeocr = Join-Path $env:TEMP "nexrag-fakeocr.exe"
Push-Location $root
try {
  go build -o $codec ./internal/deploy/rag/tools/fakecodec
  if ($LASTEXITCODE -ne 0) { throw "build fakecodec failed" }
  go build -o $fakeocr ./internal/deploy/rag/tools/fakeocr
  if ($LASTEXITCODE -ne 0) { throw "build fakeocr failed" }
} finally { Pop-Location }

$env:NEXADMIN_SERVER_PORT = "$ServerPort"
$env:NEXRAG_ENGINE = "native"
$env:NEXRAG_OBJSTORE_KIND = "local"
$env:NEXRAG_JBIG2_DECODER = $codec
$env:NEXRAG_JPX_DECODER = $codec
$env:NEXRAG_OCR_BOX_CMD = $fakeocr
$sproc = $null
try {
  $sproc = Start-Process -FilePath $ServerExe -WorkingDirectory $root -WindowStyle Hidden -PassThru `
    -RedirectStandardOutput (Join-Path $env:TEMP "pdf-external-server.out.log") `
    -RedirectStandardError (Join-Path $env:TEMP "pdf-external-server.err.log")
  if (-not (Wait-Http "$Base/healthz" 120)) { throw "server not ready" }
  Ok "server up ($Base)"

  $login = J "POST" "/auth/login" @{ type = "password"; username = $User; password = $Pass } $null
  if ($login.code -ne 0) { throw "login failed" }
  $h = @{ Authorization = "Bearer " + $login.data.accessToken }
  Ok "login"

  $model = J "POST" "/ragmodels" @{ kind = "ocr"; name = "E2E external OCR"; provider = "openai"; baseUrl = "$MockUrl/v1"; model = "mock-ocr"; enabled = $true; isDefault = $true } $h
  $modelId = $model.data.id
  $kb = J "POST" "/ragkbs" @{ name = "E2E-外部PDF-" + (Get-Date -Format "HHmmssfff"); similarity = 0.2; vectorWeight = 0.7 } $h
  $kbId = $kb.data.id
  Ok "model + kb"

  $docs = @()
  foreach ($filter in @("JBIG2Decode", "JPXDecode")) {
    $pdf = PdfStream (PdfDict $filter) ([Text.Encoding]::ASCII.GetBytes("fake-$filter"))
    $doc = J "POST" "/ragdocs" @{ kbId = $kbId; title = "E2E $filter"; filename = ("scan-" + $filter.ToLower() + ".pdf"); contentType = "application/pdf"; content = [Convert]::ToBase64String($pdf) } $h
    $id = $doc.data.id
    $docs += $id
    Ok ("create " + $filter + " pdf")
    if ($doc.data.hasText -eq $true -and $doc.data.textSource -eq "ocr") { Ok ($filter + " hook decoded + OCR") } else { Bad ($filter + " hook") ($doc | ConvertTo-Json -Compress -Depth 6) }
    $text = J "GET" "/ragdocs/$id/text" $null $h
    if ($text.data.text -like "*| Name | Age | City |*") { Ok ($filter + " text via OCR box") } else { Bad ($filter + " text") $text.data.text }
  }

  # 外部 OCR 框：扫描页版面 -> Markdown 表格
  $jpg = [IO.File]::ReadAllBytes((Join-Path $PSScriptRoot "fixtures/scan.jpg"))
  $boxPdf = PdfStream (PdfDict "DCTDecode") $jpg
  $boxDoc = J "POST" "/ragdocs" @{ kbId = $kbId; title = "E2E OCR box layout"; filename = "box-scan.pdf"; contentType = "application/pdf"; content = [Convert]::ToBase64String($boxPdf) } $h
  $boxId = $boxDoc.data.id
  $docs += $boxId
  Ok "create box-scan pdf"
  $boxText = (J "GET" "/ragdocs/$boxId/text" $null $h).data.text
  if ($boxText -like "*| Name | Age | City |*" -and $boxText -like "*| Alice | 30 | Beijing |*") { Ok "OCR box layout table" } else { Bad "OCR box layout table" $boxText }

  foreach ($id in $docs) { J "DELETE" "/ragdocs/$id" $null $h | Out-Null }
  J "DELETE" "/ragkbs/$kbId" $null $h | Out-Null
  J "DELETE" "/ragmodels/$modelId" $null $h | Out-Null
  Ok "cleanup"
} finally {
  if ($sproc -and -not $sproc.HasExited) { Stop-Process -Id $sproc.Id -Force -ErrorAction SilentlyContinue }
}
Write-Host ("contract-pdf-external: PASS=" + $script:ok + " FAIL=" + $script:fail)
if ($script:fail -gt 0) { exit 1 }
exit 0
