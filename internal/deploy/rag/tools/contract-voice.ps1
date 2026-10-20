# contract-voice.ps1 —— 用本地 mockmodel 补齐 ragvoice（ASR / TTS）真实链路自证：
#   POST /ragvoices/transcribe（multipart file → 转发 /audio/transcriptions）
#   POST /ragvoices/speech（JSON {text} → 转发 /audio/speech → audio/mpeg）
# 临时创建 asr / tts 语音配置与一个假音频文件，跑完自动清理。
#
# 前置：① nexadmin-server 已在 -BaseUrl 运行；② mockmodel 已在 -MockUrl 运行。
# 用法：pwsh -File internal/deploy/rag/tools/contract-voice.ps1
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
function Req($method, $url, $body, $headers) {
  $p = @{ Method = $method; Uri = $url; SkipHttpErrorCheck = $true; TimeoutSec = 60 }
  if ($headers) { $p.Headers = $headers }
  if ($null -ne $body) { $p.Body = ($body | ConvertTo-Json -Depth 12 -Compress); $p.ContentType = "application/json" }
  $r = Invoke-WebRequest @p
  $j = $null; try { $j = $r.Content | ConvertFrom-Json } catch {}
  [pscustomobject]@{ Status = [int]$r.StatusCode; Raw = $r.Content; Json = $j }
}

Write-Host "[0] 连接" -ForegroundColor Cyan
if ((Req GET ($MockUrl.TrimEnd("/") + "/health") $null $null).Status -ne 200) { throw "mockmodel 未就绪: " + $MockUrl }
Ok "mockmodel health"
$login = Req POST "$Api/auth/login" @{ type = "password"; username = $User; password = $Pass }
if ($login.Status -ne 200) { throw "登录失败: " + $login.Raw }
$H = @{ Authorization = "Bearer " + $login.Json.data.accessToken }
Ok "login"

$v1 = $MockUrl.TrimEnd("/") + "/v1"
$audio = Join-Path $env:TEMP ("nexrag-audio-" + $PID + ".bin")
[IO.File]::WriteAllBytes($audio, ([byte[]](0..255)))
$created = @()
try {
  Write-Host "[1] 配置 asr / tts 语音服务（指向 mockmodel）" -ForegroundColor Cyan
  $a = Req POST "$Api/ragvoices/profiles" @{ name = "cv-asr"; kind = "asr"; provider = "openai"; baseUrl = $v1; model = "mock-asr"; enabled = $true; isDefault = $true } $H
  if ($a.Status -ne 200) { Bad "create asr profile" $a.Raw } else { $created += $a.Json.data.id; Ok "create asr profile" }
  $t = Req POST "$Api/ragvoices/profiles" @{ name = "cv-tts"; kind = "tts"; provider = "openai"; baseUrl = $v1; model = "mock-tts"; voice = "alloy"; enabled = $true; isDefault = $true } $H
  if ($t.Status -ne 200) { Bad "create tts profile" $t.Raw } else { $created += $t.Json.data.id; Ok "create tts profile" }

  Write-Host "[2] ASR：POST /ragvoices/transcribe" -ForegroundColor Cyan
  $tr = Invoke-WebRequest -Uri "$Api/ragvoices/transcribe" -Method Post -Headers $H -Form @{ file = Get-Item $audio } -SkipHttpErrorCheck -TimeoutSec 60
  $tj = $null; try { $tj = $tr.Content | ConvertFrom-Json } catch {}
  if ([int]$tr.StatusCode -eq 200 -and $tj.data.text) { Ok ("transcribe 200：text=" + $tj.data.text) } else { Bad "transcribe 契约" ("status=" + $tr.StatusCode + " " + $tr.Content) }

  Write-Host "[3] TTS：POST /ragvoices/speech" -ForegroundColor Cyan
  $sp = Invoke-WebRequest -Uri "$Api/ragvoices/speech" -Method Post -Headers $H -ContentType "application/json" -Body (@{ text = "欢迎使用 nexRag 语音合成" } | ConvertTo-Json -Compress) -SkipHttpErrorCheck -TimeoutSec 60
  $ct = ""; try { $ct = [string]$sp.Headers["Content-Type"] } catch {}
  if ([int]$sp.StatusCode -eq 200 -and $sp.RawContentLength -gt 0 -and $ct -like "audio/*") { Ok ("speech 200：contentType=" + $ct + " bytes=" + $sp.RawContentLength) } else { Bad "speech 契约" ("status=" + $sp.StatusCode + " ct=" + $ct) }
}
finally {
  foreach ($id in $created) { Req DELETE "$Api/ragvoices/profiles/$id" $null $H | Out-Null }
  if (Test-Path $audio) { [IO.File]::Delete($audio) }
  Write-Host ("  [cleanup] 已删除语音配置 " + $created.Count + " 条、临时音频 1 个")
}

Write-Host ("`n== contract-voice: PASS=" + $script:okN + " FAIL=" + $script:badN + " ==")
if ($script:badN -gt 0) { exit 1 }