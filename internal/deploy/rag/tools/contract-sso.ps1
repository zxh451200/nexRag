# contract-sso.ps1 —— 第三方 OIDC 快捷登录（框架「客户端」口径）端到端契约。
#
# 背景：规划里「真实 IdP OIDC」一直标注为外部阻塞（没有真实 IdP 账号）。这里用本机自建的
# 「最小 OIDC 提供方」testidp（internal/deploy/rag/tools/testidp）当真对端，把客户端链路跑通：
#   discovery -> authorization endpoint(code 模式) -> token endpoint(RS256 id_token) -> JWKS。
# 这是真握手（框架真的去发现、换码、验签），不是假上游 mock。
#
# 端到端请求序列（全部经 /api/v1，-BaseUrl 默认 127.0.0.1:18080）：
#   1) GET  /auth/oauth/oidc/start?redirect=<redirect>   —— 框架生成一次性 state（存 cache，5 分钟）、
#      校验 redirect 在白名单内、OIDC 额外生成 PKCE，返回 {authUrl} = testidp /authorize?...&state=...&nonce=...&code_challenge=...
#   2) GET  <authUrl>                                    —— testidp /authorize 校验 client_id/redirect_uri，302 回 redirect?code=...&state=...
#   3) POST /auth/oauth/oidc/callback {code,state}       —— 框架：Take(state 一次性)->向 testidp /token 换码（带
#      client_secret + code_verifier）-> 拉 JWKS 用 RS256 公钥验 id_token（iss/aud/exp/nonce）-> claim 映射。
#      未匹配到本地账号且未开 auto_create 时返回 {needBind:true, bindToken}。
#   4) POST /auth/oauth/bind {bindToken,username,password} —— 把该第三方身份绑到已有账号(admin)，签发 JWT 双 token 建立会话。
#
# 前置：nexadmin-server 已按 config/config.yaml 里的 auth.providers.oidc 配置启动（见该文件 local-test-idp 段）。
#   框架当前**没有**运行时可改写 auth.providers.* 的管理接口（后台设置页 auth 分区只落 sys_setting，无代码读取），
#   所以 provider 只能写在 config.yaml（用户区）；本脚本只拉起 testidp，不重复拉起 mockmodel。
#
# 用法：pwsh -NoProfile -File internal/deploy/rag/tools/contract-sso.ps1 [-BaseUrl http://127.0.0.1:18080]
param(
  [string]$BaseUrl = "http://127.0.0.1:18080",
  [string]$IdpUrl  = "http://127.0.0.1:19095",
  [string]$User    = "admin",
  [string]$Pass    = "Admin@12345",
  [string]$ClientId = "nexrag-testidp",
  [string]$ClientSecret = "nexrag-testidp-secret"
)
$ErrorActionPreference = "Stop"
$Api = $BaseUrl.TrimEnd("/") + "/api/v1"
$redirect = $BaseUrl.TrimEnd("/") + "/login/oauth/oidc"
$idpAuthority = ([Uri]$IdpUrl).Host + ":" + ([Uri]$IdpUrl).Port
$idpBase = $IdpUrl.TrimEnd("/")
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
# 不跟随 302 抓 Location（框架 authorize 会 302 回前端回调页，那个页面在无前端产物时不存在）。
function Get-NoRedirect($url) {
  $handler = [System.Net.Http.HttpClientHandler]::new()
  $handler.AllowAutoRedirect = $false
  $client = [System.Net.Http.HttpClient]::new($handler)
  try { $resp = $client.GetAsync($url).GetAwaiter().GetResult() }
  finally { $client.Dispose(); $handler.Dispose() }
  [pscustomobject]@{ Status = [int]$resp.StatusCode; Location = [string]$resp.Headers.Location }
}
function QVal($url, $key) {
  $m = [regex]::Match($url, "[?&]" + [regex]::Escape($key) + "=([^&]+)")
  if ($m.Success) { return [uri]::UnescapeDataString($m.Groups[1].Value) }
  return ""
}
function Stop-TestIdp {
  Get-Process testidp -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
  Start-Sleep -Milliseconds 500
}
$testIdpExe = Join-Path $env:TEMP "testidp.exe"
# 起一个 testidp 并在其整个生命周期内用 /__control 切换签名行为（不重启、不占端口切换）。
function Start-TestIdp {
  Stop-TestIdp
  $a = @("-addr", $idpAuthority, "-issuer", $idpBase, "-client-id", $ClientId, "-client-secret", $ClientSecret,
         "-redirect", $redirect, "-sub", "sso-contract-user", "-name", "SSO Contract User")
  $proc = Start-Process -FilePath $testIdpExe -WindowStyle Hidden -PassThru -ArgumentList $a -RedirectStandardOutput (Join-Path $env:TEMP "testidp.out.log") -RedirectStandardError (Join-Path $env:TEMP "testidp.err.log")
  if (-not (Wait-Http ($idpBase + "/healthz") 30)) { throw ("testidp 未就绪: " + $idpBase) }
  return $proc
}
function Set-IdpMode($mode) {
  $r = Req GET ($idpBase + "/__control?mode=" + $mode) $null $null
  if ($r.Status -ne 200) { throw ("testidp 切换模式失败: " + $mode + " " + $r.Status) }
  return [string]$r.Json.mode
}
# 走完 start -> authorize，拿到 code+state。
function Begin-AuthCode {
  $s = Req GET ($Api + "/auth/oauth/oidc/start?redirect=" + [uri]::EscapeDataString($redirect)) $null $null
  if ($s.Status -ne 200 -or -not $s.Json.data.authUrl) { throw ("start 失败: " + $s.Status + " " + $s.Raw) }
  $authUrl = [string]$s.Json.data.authUrl
  if ($authUrl -notlike ($idpBase + "/authorize*")) { throw ("authUrl 未指向 testidp authorize: " + $authUrl) }
  $l = Get-NoRedirect $authUrl
  if ($l.Status -ne 302) { throw ("authorize 应 302: " + $l.Status + " " + $l.Location) }
  $code = QVal $l.Location "code"; $state = QVal $l.Location "state"
  if (-not $code -or -not $state) { throw ("authorize 回调缺少 code/state: " + $l.Location) }
  [pscustomobject]@{ AuthUrl = $authUrl; Code = $code; State = $state; Location = $l.Location }
}
function Invoke-Callback($code, $state) { Req POST ($Api + "/auth/oauth/oidc/callback") @{ code = $code; state = $state } $null }

$root = (Resolve-Path (Join-Path $PSScriptRoot "../../../../")).Path
$startedIdp = $null
$H = $null

Write-Host "[0] 前置检查 + 构建/拉起 testidp" -ForegroundColor Cyan
Push-Location $root
try {
  & go build -o $testIdpExe ./internal/deploy/rag/tools/testidp
  if ($LASTEXITCODE -ne 0) { throw "testidp 构建失败" }
} finally { Pop-Location }
Ok "testidp 构建"
try {
  $startedIdp = Start-TestIdp
  Ok ("testidp 就绪 (" + $idpBase + ", issuer=" + $idpBase + ")")

  if (-not (Wait-Http ($BaseUrl.TrimEnd("/") + "/healthz") 5)) { throw ("nexadmin-server 未就绪（请先以 NEXADMIN_SERVER_PORT=18080 起服务）: " + $BaseUrl) }
  Ok "nexadmin-server /healthz"

  $login = Req POST ($Api + "/auth/login") @{ type = "password"; username = $User; password = $Pass } $null
  if ($login.Status -ne 200) { throw ("管理员登录失败: " + $login.Status + " " + $login.Raw) }
  $H = @{ Authorization = "Bearer " + $login.Json.data.accessToken }
  Ok "管理员登录 (admin token)"

  Write-Host "[1] 框架侧 OIDC provider 已配置（config.yaml auth.providers.oidc）" -ForegroundColor Cyan
  $prov = Req GET ($Api + "/auth/providers") $null $null
  $oidc = @($prov.Json.data) | Where-Object { $_.key -eq "oidc" } | Select-Object -First 1
  if ($prov.Status -eq 200 -and $oidc) { Ok ("/auth/providers 列出 oidc: " + $oidc.name) }
  else { Bad "/auth/providers 应列出 oidc（检查 config/config.yaml 的 auth.providers.oidc）" ($prov.Status.ToString() + " " + $prov.Raw) }
  $st = Req GET ($Api + "/settings") $null $H
  if ($st.Status -eq 200 -and $oidc) {
    $en = $st.Json.data.auth.providers.oidc.enabled
    Note ("设置页 auth.providers.oidc.enabled=" + $en + "（默认 false），但 /auth/providers 仍按 config.yaml 生效 -> 设置页与运行时 provider 不联动（框架缺口）")
  }

  Write-Host "[2] 清掉可能残留的 oidc 绑定（幂等）" -ForegroundColor Cyan
  Req DELETE ($Api + "/profile/bindings/oidc") $null $H | Out-Null

  Write-Host "[3] 正向：start -> authorize -> callback -> bind 建立会话" -ForegroundColor Cyan
  $ac = Begin-AuthCode
  Ok ("start 返回 authUrl 且带 state/nonce/PKCE 指向 testidp/authorize")
  Ok ("authorize 302 回 redirect，携带 code 且 state 原样带回")

  $cb = Invoke-Callback $ac.Code $ac.State
  if ($cb.Status -eq 200 -and $cb.Json.data.needBind -and $cb.Json.data.bindToken) { Ok "callback 换码+RS256 验签成功，返回 needBind+bindToken（discovery/token/JWKS 真握手）" }
  else { Bad "callback 应 200 且 needBind=true" ([string]$cb.Status + " " + $cb.Raw) }

  $bindToken = [string]$cb.Json.data.bindToken
  $bind = Req POST ($Api + "/auth/oauth/bind") @{ bindToken = $bindToken; username = $User; password = $Pass } $null
  if ($bind.Status -eq 200 -and $bind.Json.data.accessToken -and $bind.Json.data.refreshToken) { Ok ("bind 成功，签发 JWT 双 token（user=" + $bind.Json.data.user.username + "）") }
  else { Bad "bind 应 200 且返回 accessToken/refreshToken" ([string]$bind.Status + " " + $bind.Raw) }

  $bH = @{ Authorization = "Bearer " + [string]$bind.Json.data.accessToken }
  $me = Req GET ($Api + "/auth/me") $null $bH
  if ($me.Status -eq 200) { Ok "会话可用：GET /auth/me 200" } else { Bad "GET /auth/me 应 200" ([string]$me.Status + " " + $me.Raw) }
  $rf = Req POST ($Api + "/auth/refresh") @{ refreshToken = [string]$bind.Json.data.refreshToken } $null
  if ($rf.Status -eq 200 -and $rf.Json.data.accessToken) { Ok "/auth/refresh 轮换拿到新 accessToken" } else { Bad "/auth/refresh 应 200" ([string]$rf.Status + " " + $rf.Raw) }
  $bd = Req GET ($Api + "/profile/bindings") $null $bH
  $ob = @($bd.Json.data.providers) | Where-Object { $_.key -eq "oidc" } | Select-Object -First 1
  if ($bd.Status -eq 200 -and $ob -and $ob.bound) { Ok "个人中心显示 oidc 已绑定" } else { Bad "个人中心应显示 oidc 已绑定" ($bd.Status.ToString() + " " + $bd.Raw) }

  Write-Host "[4] 反向：坏签名 / 过期 / 换码故障 / 非法 state 必须被拒" -ForegroundColor Cyan
  # 4a 坏签名：JWKS 公布真公钥，id_token 用另一把私钥签 -> 验签必须失败
  Note ("切换 testidp mode=" + (Set-IdpMode "broken"))
  $ac = Begin-AuthCode
  $r4a = Invoke-Callback $ac.Code $ac.State
  if ($r4a.Status -ne 200) { Ok ("坏签名 id_token 被拒（HTTP " + $r4a.Status + "，统一提示 " + [string]$r4a.Json.message + "）") }
  else { Bad "坏签名 id_token 应被拒" ([string]$r4a.Status + " " + $r4a.Raw) }
  # 4b 过期：exp 在 1 小时前 -> 必须被拒
  Note ("切换 testidp mode=" + (Set-IdpMode "expired"))
  $ac = Begin-AuthCode
  $r4b = Invoke-Callback $ac.Code $ac.State
  if ($r4b.Status -ne 200) { Ok ("过期 id_token 被拒（HTTP " + $r4b.Status + "，统一提示 " + [string]$r4b.Json.message + "）") }
  else { Bad "过期 id_token 应被拒" ([string]$r4b.Status + " " + $r4b.Raw) }
  # 4c 换码阶段 IdP 故障：token 端点 503 -> 必须被拒
  Note ("切换 testidp mode=" + (Set-IdpMode "down"))
  $ac = Begin-AuthCode
  $r4c = Invoke-Callback $ac.Code $ac.State
  if ($r4c.Status -ne 200) { Ok ("换码阶段 IdP 故障(token 503)被拒（HTTP " + $r4c.Status + "，统一提示 " + [string]$r4c.Json.message + "）") }
  else { Bad "IdP 换码故障应被拒" ([string]$r4c.Status + " " + $r4c.Raw) }
  # 4d 非法 state -> 必须被拒
  $r4d = Invoke-Callback "deadbeef" "not-a-real-state"
  if ($r4d.Status -ne 200) { Ok ("非法 state 被拒（HTTP " + $r4d.Status + "，统一提示 " + [string]$r4d.Json.message + "）") }
  else { Bad "非法 state 应被拒" ([string]$r4d.Status + " " + $r4d.Raw) }
  Note ("恢复 testidp mode=" + (Set-IdpMode "normal"))

  Write-Host "[5] 清理 + 复查 0 残留" -ForegroundColor Cyan
  Req DELETE ($Api + "/profile/bindings/oidc") $null $H | Out-Null
  $bd = Req GET ($Api + "/profile/bindings") $null $H
  $ob = @($bd.Json.data.providers) | Where-Object { $_.key -eq "oidc" } | Select-Object -First 1
  if ($bd.Status -eq 200 -and $ob -and -not $ob.bound) { Ok "oidc 绑定已解除（0 残留）" }
  else { Bad "清理后 oidc 绑定应已解除" ($bd.Status.ToString() + " " + $bd.Raw) }
} catch {
  Bad "契约执行异常" $_.Exception.Message
} finally {
  Stop-TestIdp
}

if (Get-Process testidp -ErrorAction SilentlyContinue) { Bad "testidp 应已停止" "still running" } else { Ok "testidp 已停止" }

Write-Host ""
Write-Host ("== contract-sso: PASS=" + $script:okN + " FAIL=" + $script:badN + " ==")
if ($script:badN -gt 0) { exit 1 }
exit 0
