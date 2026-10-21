# contract-crypto.ps1 —— 国密（SM2/SM3/SM4）能力端到端契约（真实后端 + 真实 MySQL）。
#   自起一个带国密环境变量的 nexadmin-server 实例（默认 18081），验证：
#   (1) 匿名访问 /ragops/crypto/status 与 /ragops/crypto/selftest -> 401
#   (2) GET  /ragops/crypto/status   -> cipher=sm4 / digest=sm3 / guomi=true / keySource=env /
#                                       cipherLabel="SM4-GCM" / digestLabel="SM3" / sm2Available=true
#   (3) POST /ragops/crypto/selftest -> allOk=true 且 SM3/SM4 标准向量通过、SM4 往返一致、SM2 验签通过且篡改被拒
#   (4) 真实落库贯通：建 KB -> 建 sync-source(config.urls 非空) -> 直查 MySQL 断言 config 含 "sm4:v1:" 前缀
#       （证明确实走 SM4-GCM 而非框架 AES 的 enc:v1:）-> GET 列表断言回显打码 "********" -> DELETE 清掉 -> 0 残留
#   finally 只按 PID 停掉自己起的进程，删除临时 KB / 数据源。
#
# 前置：① 本机 MySQL（phpStudy 127.0.0.1:3306 库 nexrag）；② go 可用（未给 -ServerExe 时自建）；③ 超管可登录。
# 用法：pwsh -File internal/deploy/rag/tools/contract-crypto.ps1 [-ServerPort 18081] [-ServerExe <nexadmin-server.exe>]
param(
  [string]$ServerExe = "",
  [int]$ServerPort   = 18081,
  [string]$User      = "admin",
  [string]$Pass      = "Admin@12345",
  [string]$MysqlExe  = "",
  [string]$DbHost    = "127.0.0.1",
  [int]$DbPort       = 3306,
  [string]$DbUser    = "root",
  [string]$DbPass    = "123456",
  [string]$DbName    = "nexrag"
)
$ErrorActionPreference = "Stop"
$Base = "http://127.0.0.1:$ServerPort"
$Api  = $Base + "/api/v1"
$root = (Resolve-Path (Join-Path $PSScriptRoot "..\..\..\..")).Path

$script:okN = 0; $script:badN = 0; $script:skipN = 0
function Ok($m){ $script:okN++; Write-Host ("  [PASS] " + $m) -ForegroundColor Green }
function Bad($m, $e){ $script:badN++; Write-Host ("  [FAIL] " + $m + " :: " + $e) -ForegroundColor Red }
function Note($m){ Write-Host ("  [note] " + $m) -ForegroundColor DarkGray }
function Skip($m){ $script:skipN++; Write-Host ("  [SKIP] " + $m) -ForegroundColor Yellow }
function Cnt($x){ if ($null -eq $x) { 0 } else { @($x).Count } }

function Get-J($u, $h){ Invoke-RestMethod -Uri ("$Api$u") -Method Get -Headers $h -TimeoutSec 30 }
function Get-W($u, $h){ Invoke-WebRequest -Uri ("$Api$u") -Method Get -Headers $h -SkipHttpErrorCheck -TimeoutSec 60 }
function Post-J($u, $o, $h){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 8 -Compress }
  Invoke-RestMethod -Uri ("$Api$u") -Method Post -Headers $h -Body $b -ContentType "application/json" -TimeoutSec 60
}
function Del-W($u, $h){ Invoke-WebRequest -Uri ("$Api$u") -Method Delete -Headers $h -SkipHttpErrorCheck -TimeoutSec 60 }
function Anon-Get($u){ Invoke-WebRequest -Uri ("$Api$u") -Method Get -SkipHttpErrorCheck -TimeoutSec 30 }
function Anon-Post($u){ Invoke-WebRequest -Uri ("$Api$u") -Method Post -Body "{}" -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 30 }

function Wait-Http($url, $seconds) {
  $deadline = (Get-Date).AddSeconds($seconds)
  while ((Get-Date) -lt $deadline) {
    try { $r = Invoke-WebRequest -Uri $url -SkipHttpErrorCheck -TimeoutSec 3; if ($r -and [int]$r.StatusCode -ge 200 -and [int]$r.StatusCode -lt 300) { return $true } } catch {}
    Start-Sleep -Milliseconds 700
  }
  return $false
}

# ---- MySQL 客户端定位 + 查询辅助（长选项，兼容 phpStudy）----
if (-not $MysqlExe) {
  if ($env:NEXRAG_MYSQL_EXE) { $MysqlExe = $env:NEXRAG_MYSQL_EXE }
  elseif (Test-Path 'D:\chengxu\phpstudy_pro\Extensions\MySQL8.0.12\bin\mysql.exe') { $MysqlExe = 'D:\chengxu\phpstudy_pro\Extensions\MySQL8.0.12\bin\mysql.exe' }
  else { $c = Get-Command mysql -ErrorAction SilentlyContinue; if ($c) { $MysqlExe = $c.Source } }
}
function Mysql-Raw($sql){
  $out = & $MysqlExe --host=$DbHost --port=$DbPort --user=$DbUser --password=$DbPass --protocol=tcp -N -B -e $sql 2>$null
  return (($out | Out-String).Trim())
}

$stamp  = Get-Date -Format "MMddHHmmss"
$kbName = "crypto-kb-" + $stamp
$srcName = "crypto-e2e-" + $stamp
# 32 字节主密钥（64 hex），随进程 env 注入子进程。
$envKeyHex = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"

$H = $null; $kbId = $null; $srcId = $null
$sproc = $null

if (-not $MysqlExe -or -not (Test-Path $MysqlExe)) { Write-Host ("[FAIL] MySQL 客户端未找到（用 -MysqlExe 指定）: " + $MysqlExe) -ForegroundColor Red; exit 2 }
if (-not $ServerExe) {
  $ServerExe = Join-Path $env:TEMP "nexadmin-server-crypto.exe"
  Write-Host "[0] 未提供 -ServerExe，自建 nexadmin-server" -ForegroundColor Cyan
  Push-Location $root
  try { go build -o $ServerExe ./cmd/server; if ($LASTEXITCODE -ne 0) { throw "go build 失败" } } finally { Pop-Location }
}
if (-not (Test-Path $ServerExe)) { Write-Host ("[FAIL] ServerExe 不存在: " + $ServerExe) -ForegroundColor Red; exit 2 }

# 环境变量：名字与 internal/ragcrypto 完全一致；子进程（nexadmin-server）继承。
$env:NEXADMIN_SERVER_PORT  = "$ServerPort"
$env:NEXRAG_CRYPTO_ALGO    = "sm4"
$env:NEXRAG_DIGEST         = "sm3"
$env:NEXRAG_CRYPTO_KEY     = $envKeyHex

try {
  Write-Host ("[0] 启第二个 nexadmin-server ($Base)，国密: SM4-GCM + SM3，主密钥来自 NEXRAG_CRYPTO_KEY") -ForegroundColor Cyan
  $sproc = Start-Process -FilePath $ServerExe -WorkingDirectory $root -WindowStyle Hidden -PassThru `
      -RedirectStandardOutput (Join-Path $env:TEMP "contract-crypto-server.out.log") `
      -RedirectStandardError  (Join-Path $env:TEMP "contract-crypto-server.err.log")
  if (-not (Wait-Http "$Base/healthz" 60)) { throw ("nexadmin-server($ServerPort) 未就绪") }
  Ok ("server up ($Base)")

  Write-Host "[1] 匿名访问两个接口 -> 401" -ForegroundColor Cyan
  $a1 = Anon-Get "/ragops/crypto/status"
  if ([int]$a1.StatusCode -eq 401) { Ok "匿名 GET /ragops/crypto/status -> 401" } else { Bad "匿名 status 应 401" ("status=" + $a1.StatusCode) }
  $a2 = Anon-Post "/ragops/crypto/selftest"
  if ([int]$a2.StatusCode -eq 401) { Ok "匿名 POST /ragops/crypto/selftest -> 401" } else { Bad "匿名 selftest 应 401" ("status=" + $a2.StatusCode) }

  Write-Host "[2] 登录超管" -ForegroundColor Cyan
  $loginBody = @{ type="password"; username=$User; password=$Pass } | ConvertTo-Json -Compress
  $login = Invoke-RestMethod -Uri "$Api/auth/login" -Method Post -Body $loginBody -ContentType "application/json"
  if ($login.code -ne 0 -or -not $login.data.accessToken) { throw ("登录失败: " + ($login | ConvertTo-Json -Compress)) }
  $H = @{ Authorization = "Bearer " + $login.data.accessToken }
  Ok ("login (" + $User + ")")

  Write-Host "[3] GET /ragops/crypto/status" -ForegroundColor Cyan
  $st = Get-J "/ragops/crypto/status" $H
  if ($st.code -eq 0) { Ok "status -> 200" } else { Bad "status" ($st | ConvertTo-Json -Compress) }
  $d = $st.data
  if ([string]$d.cipher -eq "sm4") { Ok "cipher=sm4" } else { Bad "cipher 应 sm4" ([string]$d.cipher) }
  if ([string]$d.digest -eq "sm3") { Ok "digest=sm3" } else { Bad "digest 应 sm3" ([string]$d.digest) }
  if ($d.guomi -eq $true) { Ok "guomi=true" } else { Bad "guomi 应 true" ([string]$d.guomi) }
  if ([string]$d.keySource -eq "env") { Ok "keySource=env" } else { Bad "keySource 应 env" ([string]$d.keySource) }
  if ([string]$d.cipherLabel -eq "SM4-GCM") { Ok ('cipherLabel="SM4-GCM"') } else { Bad 'cipherLabel 应 "SM4-GCM"' ([string]$d.cipherLabel) }
  if ([string]$d.digestLabel -eq "SM3") { Ok ('digestLabel="SM3"') } else { Bad 'digestLabel 应 "SM3"' ([string]$d.digestLabel) }
  if ($d.sm2Available -eq $true) { Ok "sm2Available=true" } else { Bad "sm2Available 应 true" ([string]$d.sm2Available) }

  Write-Host "[4] POST /ragops/crypto/selftest" -ForegroundColor Cyan
  $se = Post-J "/ragops/crypto/selftest" $null $H
  if ($se.code -eq 0) { Ok "selftest -> 200" } else { Bad "selftest" ($se | ConvertTo-Json -Compress) }
  if ($se.data.allOk -eq $true) { Ok "allOk=true" } else { Bad "allOk 应 true" ($se | ConvertTo-Json -Compress) }
  if ($se.data.sm3.vectorOk -eq $true) { Ok ("sm3.vectorOk=true (digest=" + $se.data.sm3.digestHex + ")") } else { Bad "sm3.vectorOk 应 true" ($se.data.sm3 | ConvertTo-Json -Compress) }
  if ($se.data.sm4.vectorOk -eq $true) { Ok ("sm4.vectorOk=true (cipher=" + $se.data.sm4.cipherHex + ")") } else { Bad "sm4.vectorOk 应 true" ($se.data.sm4 | ConvertTo-Json -Compress) }
  if ($se.data.sm4.roundTrip -eq $true) { Ok "sm4.roundTrip=true" } else { Bad "sm4.roundTrip 应 true" "" }
  if ($se.data.sm2.verified -eq $true) { Ok "sm2.verified=true" } else { Bad "sm2.verified 应 true" "" }
  if ($se.data.sm2.tamperRejected -eq $true) { Ok "sm2.tamperRejected=true" } else { Bad "sm2.tamperRejected 应 true" "" }

  Write-Host "[5] 真实落库贯通（config 走 SM4-GCM -> 库里 sm4:v1: 前缀；回显打码）" -ForegroundColor Cyan
  $kb = Post-J "/ragkbs" @{ name=$kbName; description="crypto contract" } $H
  if ($kb.code -eq 0 -and $kb.data.id) { $kbId = [string]$kb.data.id; Ok ("建知识库 (" + $kbId + ")") }
  else { throw ("建库失败: " + ($kb | ConvertTo-Json -Compress)) }

  $rawUrl = "http://example.com/a-" + $stamp + ".md"
  $src = Post-J "/ragdocs/sync-sources" @{ kbId=$kbId; kind="web"; name=$srcName; config=@{ urls=$rawUrl } } $H
  if ($src.code -eq 0 -and $src.data.id) { $srcId = [string]$src.data.id; Ok ("建数据源 (" + $srcId + ")") }
  else { throw ("建数据源失败: " + ($src | ConvertTo-Json -Compress)) }

  $dbConfig = Mysql-Raw ("SELECT config FROM " + $DbName + ".biz_rag_sync_source WHERE id=" + $srcId)
  if ($dbConfig -like "*sm4:v1:*") { Ok "MySQL config 含 sm4:v1: 前缀（确实走 SM4-GCM）" }
  else { Bad "config 应含 sm4:v1: 前缀" ("config=" + $dbConfig) }
  if ($dbConfig -notlike "*enc:v1:*") { Ok "config 不含 enc:v1:（未走框架 AES-256-GCM）" } else { Bad "config 不应含 enc:v1:" ("config=" + $dbConfig) }
  if ($dbConfig -notlike ("*" + $rawUrl + "*")) { Ok "明文 URL 未落库（已加密）" } else { Bad "明文 URL 不应落库" ("config=" + $dbConfig) }

  $list = Get-J ("/ragdocs/sync-sources?kbId=" + $kbId + "&pageSize=200") $H
  $hit = @($list.data.list | Where-Object { [string]$_.id -eq $srcId })
  if ((Cnt $hit) -eq 1) { Ok "GET 列表含该数据源" } else { Bad "列表应含该数据源" ("hits=" + (Cnt $hit)) }
  $u = if ((Cnt $hit) -eq 1) { [string]$hit[0].config.urls } else { "" }
  if ($u -eq "********") { Ok "回显 config.urls 打码为 ********" } else { Bad "config.urls 应打码 ********" ("urls=" + $u) }

  Write-Host "[6] 清理（删数据源 -> DB/API 复查 0 残留）" -ForegroundColor Cyan
  $ds = Del-W ("/ragdocs/sync-sources/" + $srcId) $H
  if ([int]$ds.StatusCode -eq 200) { Ok "DELETE 数据源 -> 200" } else { Bad "DELETE 数据源应 200" ("status=" + $ds.StatusCode) }
  $left = Mysql-Raw ("SELECT COUNT(*) FROM " + $DbName + ".biz_rag_sync_source WHERE id=" + $srcId)
  if ([int]$left -eq 0) { Ok "DB 复查：数据源 0 残留" } else { Bad "DB 应 0 残留" ("count=" + $left) }
  $list2 = Get-J ("/ragdocs/sync-sources?kbId=" + $kbId + "&pageSize=200") $H
  $hit2 = @($list2.data.list | Where-Object { [string]$_.id -eq $srcId })
  if ((Cnt $hit2) -eq 0) { Ok "API 复查：数据源 0 残留" } else { Bad "API 应 0 残留" ("hits=" + (Cnt $hit2)) }
  $srcId = $null
}
catch { Bad "fatal" $_.Exception.Message }
finally {
  Write-Host "[7] 收尾" -ForegroundColor Cyan
  try {
    if ($H) {
      if ($srcId) { Del-W ("/ragdocs/sync-sources/" + $srcId) $H | Out-Null }
      if ($kbId)  { $rk = Del-W ("/ragkbs/" + $kbId) $H; if ([int]$rk.StatusCode -eq 200) { Ok ("DELETE 知识库 (" + $kbId + ")") } else { Bad "DELETE 知识库应 200" ("status=" + $rk.StatusCode) } }
    } else { Note "未登录，跳过 API 清理" }
  } catch { Bad "cleanup" $_.Exception.Message }
  if ($sproc -and -not $sproc.HasExited) {
    try { Stop-Process -Id $sproc.Id -Force -ErrorAction SilentlyContinue; Write-Host ("  [cleanup] 已停止自带 server PID=" + $sproc.Id) -ForegroundColor DarkGray } catch {}
  }
}

Write-Host ("`n== contract-crypto: PASS=" + $script:okN + " FAIL=" + $script:badN + " SKIP=" + $script:skipN + " ==")
if ($script:badN -gt 0) { exit 1 }
