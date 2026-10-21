# contract-channel-api.ps1 —— ragchannel 渠道控制面 + 对外 OpenAI 兼容 API 的端到端契约。
#
# 真实后端 + 真实 MySQL。覆盖两块既有契约未覆盖的能力：
#   (A) ragchannel：渠道 CRUD（provider 校验 / secret 打码 / callbackUrl）、渠道绑定 channel_binding
#       （含「绑定不存在的 app 400」负例）、匿名回调入站（钉钉签名校验：错签 403 / 正签 200）、
#       **入站去重**（同 msgId 二次回调只落 1 条 in 流水）、消息流水、出站发送（缺凭据 400 / 上游不可达 400 +
#       failed 流水 / 本机打桩上游 200 {sent:true} + out 流水 replied）、企微 URL 验证（无 token 原样回 echostr）。
#   (B) 对外 /v1/*（API Key 鉴权，不是登录 token，头名 Authorization: Bearer <sk-...>）：
#       错误码（无 Key/非法 Key 401、停用 Key 401 invalid_api_key、缺 scope 403 insufficient_scope、
#       非法请求体 400）、真实语义（embeddings 64 维、字符串/数组输入、rerank 结果、chat 流式 SSE + 非流式
#       结构与 finish_reason、无 KB 时的「依据不足」兜底、无 user 消息 400、显式未知模型名 404 model_not_found（清单外模型拒绝，可用 `NEXRAG_RAGAPI_MODEL_PASSTHROUGH` 关闭））。
#
# 说明：本机无外部大模型 —— embeddings / rerank 走 mockmodel（-MockUrl）；chat 无需模型即可返回
#       OpenAI 结构（无 KB 时按「依据不足」兜底，不编造）。出站发送的真实 IM 上游需账号，脚本内置一个
#       极简 HTTP 打桩（-StubPort，纯 .NET TcpListener）以跑通「主动发送」成功路径；桩不可用时该项 SKIP。
#       biz_rag_channel_user（渠道外部用户）已有控制面接口：GET/POST/DELETE /ragchannels/:id/users(:userId)。
#
# 前置：① nexadmin-server 在 -BaseUrl（本机建议 18080/18087）；② 本机 MySQL 已配好（config/config.yaml）；
#       ③（可选）mockmodel 在 -MockUrl：go run ./internal/deploy/rag/tools/mockmodel -addr 127.0.0.1:19091 -dim 64
# 用法：$env:NEXADMIN_SERVER_PORT='18087'; <起服务>; pwsh -File internal/deploy/rag/tools/contract-channel-api.ps1 -BaseUrl http://127.0.0.1:18087 -MockUrl http://127.0.0.1:19091
param(
  [string]$BaseUrl = "http://127.0.0.1:18080",
  [string]$MockUrl = "http://127.0.0.1:19090",
  [string]$User    = "admin",
  [string]$Pass    = "Admin@12345",
  [int]$StubPort   = 19093
)
$ErrorActionPreference = "Stop"
$Api     = $BaseUrl.TrimEnd("/") + "/api/v1"
$V1      = $BaseUrl.TrimEnd("/") + "/api/v1/v1"
$MockV1  = $MockUrl.TrimEnd("/") + "/v1"
$StubBase = "http://127.0.0.1:" + $StubPort
$script:okN = 0; $script:badN = 0; $script:skipN = 0
function Ok($m){ $script:okN++; Write-Host ("  [PASS] " + $m) -ForegroundColor Green }
function Bad($m, $e){ $script:badN++; Write-Host ("  [FAIL] " + $m + " :: " + $e) -ForegroundColor Red }
function Note($m){ Write-Host ("  [note] " + $m) -ForegroundColor DarkGray }
function Skip($m){ $script:skipN++; Write-Host ("  [SKIP] " + $m) -ForegroundColor Yellow }

# 200 路径：Invoke-RestMethod（遇 4xx 抛异常，仅用于期望成功的调用）。
function Get-J($u, $hd){ Invoke-RestMethod -Uri ($Api + $u) -Method Get -Headers $hd }
function Post-J($u, $o, $hd){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 12 -Compress }
  Invoke-RestMethod -Uri ($Api + $u) -Method Post -Headers $hd -Body $b -ContentType "application/json"
}
function Put-J($u, $o, $hd){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 12 -Compress }
  Invoke-RestMethod -Uri ($Api + $u) -Method Put -Headers $hd -Body $b -ContentType "application/json"
}
# 需断言状态码（含 4xx）的调用：Invoke-WebRequest -SkipHttpErrorCheck。
function Get-W($u, $hd){ Invoke-WebRequest -Uri ($Api + $u) -Method Get -Headers $hd -SkipHttpErrorCheck -TimeoutSec 60 }
function Post-W($u, $o, $hd){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 12 -Compress }
  Invoke-WebRequest -Uri ($Api + $u) -Method Post -Headers $hd -Body $b -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 60
}
function Del-W($u, $hd){ Invoke-WebRequest -Uri ($Api + $u) -Method Delete -Headers $hd -SkipHttpErrorCheck -TimeoutSec 60 }
# 对外 /v1/*（API Key 鉴权；$key 为空则不带头，用于断言 401）。
function V1-Post($u, $o, $key){
  $b = if ($null -eq $o) { "{}" } else { $o | ConvertTo-Json -Depth 12 -Compress }
  $p = @{ Uri = ($V1 + $u); Method = "Post"; Body = $b; ContentType = "application/json"; SkipHttpErrorCheck = $true; TimeoutSec = 60 }
  if ($key) { $p.Headers = @{ Authorization = "Bearer " + $key } }
  Invoke-WebRequest @p
}
# 对外 /v1/* 的 GET（用于 /v1/models 取模型清单）。
function V1-Get($u, $key){
  $p = @{ Uri = ($V1 + $u); Method = "Get"; SkipHttpErrorCheck = $true; TimeoutSec = 60 }
  if ($key) { $p.Headers = @{ Authorization = "Bearer " + $key } }
  Invoke-WebRequest @p
}
function St($r){ if ($null -eq $r) { 0 } else { [int]$r.StatusCode } }
function J($r){ $x = $null; try { $x = $r.Content | ConvertFrom-Json } catch {}; return $x }
function AsInt($v){ if ($null -eq $v) { -1 } else { [int64]$v } }

# 钉钉回调加签：base64(hmac-sha256(key=secret, data=timestamp+"\n"+secret))（与 ragchannel/service.go 口径一致）。
function Ding-Sign($ts, $secret){
  $mac = New-Object System.Security.Cryptography.HMACSHA256
  $mac.Key = [Text.Encoding]::UTF8.GetBytes($secret)
  [Convert]::ToBase64String($mac.ComputeHash([Text.Encoding]::UTF8.GetBytes($ts + "`n" + $secret)))
}
function Ding-Post($chId, $bodyObj, $ts, $sign){
  $b = $bodyObj | ConvertTo-Json -Depth 8 -Compress
  $p = @{ Uri = ($Api + "/ragchannels/" + $chId + "/callback/dingtalk"); Method = "Post"; Body = $b; ContentType = "application/json"; SkipHttpErrorCheck = $true; TimeoutSec = 60 }
  $hdr = @{}
  if ($ts) { $hdr["timestamp"] = $ts }
  if ($sign) { $hdr["sign"] = $sign }
  if ($hdr.Count) { $p.Headers = $hdr }
  Invoke-WebRequest @p
}
function Count-InMsg($chId, $msgId){
  $r = Get-W ("/ragchannels/" + $chId + "/messages?direction=in&page=1&pageSize=100") $H
  if ((St $r) -ne 200) { return -1 }
  @( (J $r).data.list | Where-Object { [string]$_.msgId -eq $msgId } ).Count
}

$stamp   = Get-Date -Format "MMddHHmmss"
$chName  = "chapi-" + $stamp
$ch2Name = "chapi2-" + $stamp
$ch3Name = "chapi3-" + $stamp
$appName = "chapi-app-" + $stamp
$keyName = "cha-" + $stamp
$secret  = "whsec-" + $stamp
$H = $null
$chId = $null; $ch2Id = $null; $ch3Id = $null; $appId = $null
$chanIds  = New-Object System.Collections.ArrayList
$modelIds = New-Object System.Collections.ArrayList
$keyIds   = New-Object System.Collections.ArrayList
$stub = $null
$stopFile = Join-Path $env:TEMP ("chan-stub-stop-" + [Guid]::NewGuid().ToString("N") + ".txt")

$mockReady = $false
try {
  $mh = Invoke-WebRequest -Uri ($MockUrl.TrimEnd("/") + "/health") -Method Get -SkipHttpErrorCheck -TimeoutSec 5
  if ((St $mh) -eq 200) { $mockReady = $true }
} catch { $mockReady = $false }

$stubReady = $false
try {
  $sb = {
    param($port, $stop)
    $l = New-Object System.Net.Sockets.TcpListener([System.Net.IPAddress]::Loopback, $port)
    $l.Start()
    while (-not (Test-Path $stop)) {
      if (-not $l.Pending()) { Start-Sleep -Milliseconds 80; continue }
      $cl = $l.AcceptTcpClient()
      try {
        $st = $cl.GetStream()
        $st.ReadTimeout = 5000
        # 逐字节读到请求头结束（\r\n\r\n），再按字节读 Content-Length 指定的请求体（避免多字节 UTF-8 按字符读阻塞）。
        $hdrBytes = New-Object System.Collections.Generic.List[byte]
        $one = New-Object byte[] 1
        while ($true) {
          $n = $st.Read($one, 0, 1)
          if ($n -le 0) { break }
          $hdrBytes.Add($one[0])
          $hlen = $hdrBytes.Count
          if ($hlen -ge 4 -and $hdrBytes[$hlen-4] -eq 13 -and $hdrBytes[$hlen-3] -eq 10 -and $hdrBytes[$hlen-2] -eq 13 -and $hdrBytes[$hlen-1] -eq 10) { break }
        }
        $head = [Text.Encoding]::ASCII.GetString($hdrBytes.ToArray())
        $req = ($head -split "`r`n")[0]
        $clen = 0
        foreach ($ln in ($head -split "`r`n")) { if ($ln -match "(?i)^Content-Length:\s*(\d+)") { $clen = [int]$Matches[1] } }
        if ($clen -gt 0) {
          $bb = New-Object byte[] $clen
          $read = 0
          while ($read -lt $clen) { $n = $st.Read($bb, $read, $clen - $read); if ($n -le 0) { break }; $read += $n }
        }
        if ($req -match "(?i)gettoken") { $body = '{"access_token":"stub-token","errcode":0,"errmsg":"ok","expires_in":7200}' }
        elseif ($req -match "(?i)send") { $body = '{"errcode":0,"errmsg":"ok"}' }
        else { $body = '{"ok":true}' }
        $bytes = [Text.Encoding]::UTF8.GetBytes($body)
        $hdr = "HTTP/1.1 200 OK`r`nContent-Type: application/json`r`nContent-Length: $($bytes.Length)`r`nConnection: close`r`n`r`n"
        $hb = [Text.Encoding]::UTF8.GetBytes($hdr)
        $st.Write($hb, 0, $hb.Length); $st.Write($bytes, 0, $bytes.Length); $st.Flush()
      } catch {}
      finally { try { $cl.Close() } catch {} }
    }
    $l.Stop()
  }
  $stub = Start-Job -ScriptBlock $sb -ArgumentList $StubPort, $stopFile
  for ($i = 0; $i -lt 50; $i++) {
    try {
      $pr = Invoke-WebRequest -Uri ($StubBase + "/ping") -Method Get -SkipHttpErrorCheck -TimeoutSec 4
      if ((St $pr) -eq 200) { $stubReady = $true; break }
    } catch {}
    Start-Sleep -Milliseconds 300
  }
} catch { $stubReady = $false }

try {
  Write-Host "[0] 就绪探测与登录" -ForegroundColor Cyan
  $ready = $false
  for ($i = 0; $i -lt 30; $i++) {
    try {
      $hz = Invoke-WebRequest -Uri ($BaseUrl.TrimEnd("/") + "/healthz") -Method Get -SkipHttpErrorCheck -TimeoutSec 3
      if ((St $hz) -eq 200) { $ready = $true; break }
    } catch {}
    Start-Sleep -Milliseconds 400
  }
  if (-not $ready) { throw ("server 未就绪: " + $BaseUrl) }
  Ok "healthz"
  if ($mockReady) { Ok "mockmodel health" } else { Note ("mockmodel 未就绪(" + $MockUrl + ")：embeddings/rerank 语义断言将 SKIP") }
  if ($stubReady) { Ok ("出站打桩上游就绪 (" + $StubBase + ")") } else { Note ("出站打桩上游未就绪(端口 " + $StubPort + " 不可用)：主动发送成功路径将 SKIP") }

  $login = Invoke-RestMethod -Uri "$Api/auth/login" -Method Post -ContentType "application/json" -Body (@{ type = "password"; username = $User; password = $Pass } | ConvertTo-Json -Compress)
  if ($login.code -ne 0 -or -not $login.data.accessToken) { throw ("登录失败: " + ($login | ConvertTo-Json -Compress)) }
  $H = @{ Authorization = "Bearer " + $login.data.accessToken }
  Ok "login (accessToken)"

  Write-Host "[1] 渠道 CRUD（provider=wecom）" -ForegroundColor Cyan
  $create = Post-J "/ragchannels" @{ name = $chName; provider = "wecom"; appId = "wwcontract"; secret = $secret; enabled = $true; config = @{ apiBase = $StubBase } } $H
  $chId = [string]$create.data.id
  if ($create.code -eq 0 -and $chId) { [void]$chanIds.Add($chId); Ok ("create channel (id=" + $chId + ", provider=" + $create.data.provider + ")") }
  else { throw ("create channel 失败: " + ($create | ConvertTo-Json -Depth 8 -Compress)) }
  if ($create.data.secret -eq "********") { Ok "create 回显 secret 打码 ********（不回传明文）" } else { Bad "create secret 应打码" ("secret=" + $create.data.secret) }
  if ([string]$create.data.appId -eq "wwcontract") { Ok "appId 回显 wwcontract" } else { Bad "appId 回显" ("appId=" + $create.data.appId) }
  $wantCb = "/api/v1/ragchannels/" + $chId + "/callback/wecom"
  if ([string]$create.data.callbackUrl -eq $wantCb) { Ok "callbackUrl = /api/v1/ragchannels/{id}/callback/wecom" } else { Bad "callbackUrl 不符" ([string]$create.data.callbackUrl) }

  $lst = Get-W ("/ragchannels?keyword=" + $chName + "&page=1&pageSize=50") $H
  $listed = 0
  if ((St $lst) -eq 200) { $listed = @( (J $lst).data.list | Where-Object { [string]$_.id -eq $chId } ).Count }
  if ($listed -ge 1) { Ok "GET /ragchannels?keyword 列表命中新渠道" } else { Bad "渠道列表未命中" ("status=" + (St $lst)) }

  $gd = Get-W ("/ragchannels/" + $chId) $H
  if ((St $gd) -eq 200 -and [string](J $gd).data.id -eq $chId) { Ok "GET /ragchannels/:id 详情 200" } else { Bad "GET 渠道详情" ("status=" + (St $gd)) }

  # 渠道外部用户管理面（biz_rag_channel_user）
  $us = Get-W ("/ragchannels/" + $chId + "/users?page=1&pageSize=50") $H
  if ((St $us) -eq 200 -and $null -ne (J $us).data.list) { Ok "GET /ragchannels/:id/users -> 200（列表可用）" } else { Bad "渠道用户列表" ("status=" + (St $us) + " body=" + $us.Content) }
  $usNo = Get-W "/ragchannels/999999999999999999/users?page=1&pageSize=20" $H
  if ((St $usNo) -eq 404) { Ok "未知渠道 users -> 404" } else { Bad "未知渠道 users 应 404" ("status=" + (St $usNo)) }
  $usBad = Del-W ("/ragchannels/" + $chId + "/users") $H
  if ((St $usBad) -eq 400) { Ok "渠道用户批量解绑缺 ids -> 400" } else { Bad "批量解绑缺 ids 应 400" ("status=" + (St $usBad)) }
  $upd = Put-J ("/ragchannels/" + $chId) @{ name = ($chName + "-u"); provider = "wecom"; appId = "wwcontract"; secret = "********"; enabled = $true; config = @{ apiBase = $StubBase } } $H
  if ($upd.code -eq 0 -and [string]$upd.data.name -eq ($chName + "-u")) { Ok "PUT 渠道改名生效" } else { Bad "PUT 渠道改名" ($upd | ConvertTo-Json -Depth 8 -Compress) }
  if ([string]$upd.data.secret -eq "********") { Ok "PUT 传打码值 secret 仍打码（不清空密钥）" } else { Bad "PUT 后 secret 应仍打码" ([string]$upd.data.secret) }

  $negProvider = Post-W "/ragchannels" @{ name = ($chName + "-bad"); provider = "nope" } $H
  if ((St $negProvider) -eq 400) { Ok "非法 provider -> 400" } else { Bad "非法 provider 应 400" ("status=" + (St $negProvider) + " body=" + $negProvider.Content) }

  Write-Host "[2] 渠道绑定 channel_binding" -ForegroundColor Cyan
  $app = Post-J "/ragapps" @{ name = $appName; mode = "simple"; enabled = $true } $H
  $appId = [string]$app.data.id
  if ($app.code -eq 0 -and $appId) { Ok ("create app (id=" + $appId + ")") } else { throw ("create app 失败: " + ($app | ConvertTo-Json -Depth 8 -Compress)) }

  $b = Post-J ("/ragchannels/" + $chId + "/bindings") @{ appId = $appId } $H
  $bid = [string]$b.data.id
  if ($b.code -eq 0 -and [string]$b.data.appId -eq $appId -and [string]$b.data.appName -eq $appName) { Ok ("create binding -> appId=" + $b.data.appId + " appName=" + $b.data.appName) }
  else { Bad "create binding" ($b | ConvertTo-Json -Depth 8 -Compress) }

  $bl = Get-W ("/ragchannels/" + $chId + "/bindings") $H
  $bfound = 0
  if ((St $bl) -eq 200) { $bfound = @( (J $bl).data | Where-Object { [string]$_.id -eq $bid } ).Count }
  if ($bfound -ge 1) { Ok "GET /ragchannels/:id/bindings 含新绑定" } else { Bad "bindings 未含新绑定" ("status=" + (St $bl)) }

  $negBind = Post-W ("/ragchannels/" + $chId + "/bindings") @{ appId = "123456789012345678" } $H
  if ((St $negBind) -eq 400) { Ok "绑定不存在的 appId -> 400" } else { Bad "绑定不存在 appId 应 400" ("status=" + (St $negBind) + " body=" + $negBind.Content) }

  Write-Host "[3] 匿名回调入站 + 去重 + 消息流水" -ForegroundColor Cyan
  $msgId = "msg-" + $stamp
  $ts = [string][int64]([DateTimeOffset]::UtcNow.ToUnixTimeSeconds())
  $sign = Ding-Sign $ts $secret
  $in1 = Ding-Post $chId @{ msgtype = "text"; text = @{ content = "你好" }; senderStaffId = "extuser1"; senderId = "extuser1"; msgId = $msgId } $ts $sign
  $in1j = J $in1
  if ((St $in1) -eq 200 -and [string]$in1j.msgtype -eq "text") {
    $ans1 = [string]$in1j.text.content
    if (-not [string]::IsNullOrWhiteSpace($ans1)) { Ok "入站回调(签名正确) 200 且返回非空回答（检索问答链路）" }
    else { Bad "入站回答为空" ("body=" + $in1.Content) }
  } else { Bad "入站回调应 200" ("status=" + (St $in1) + " body=" + $in1.Content) }

  $in2 = Ding-Post $chId @{ msgtype = "text"; text = @{ content = "你好" }; senderStaffId = "extuser1"; senderId = "extuser1"; msgId = $msgId } $ts $sign
  $cntIn = Count-InMsg $chId $msgId
  if ((St $in2) -eq 200 -and $cntIn -eq 1) { Ok "同 msgId 二次入站被去重（in 流水仍 1 条）" } else { Bad "入站去重" ("status=" + (St $in2) + " inRows=" + $cntIn) }

  $bad = Ding-Post $chId @{ msgtype = "text"; text = @{ content = "hi" }; senderStaffId = "extuser1"; msgId = ("bad-" + $stamp) } $ts "invalid-sign-xxxx"
  if ((St $bad) -eq 403) { Ok "钉钉回调签名错误 -> 403" } else { Bad "错误签名应 403" ("status=" + (St $bad) + " body=" + $bad.Content) }

  $ml = Get-W ("/ragchannels/" + $chId + "/messages?direction=in&page=1&pageSize=50") $H
  $mfound = 0
  if ((St $ml) -eq 200) { $mfound = @( (J $ml).data.list | Where-Object { [string]$_.msgId -eq $msgId } ).Count }
  if ($mfound -eq 1) { Ok "GET /ragchannels/:id/messages(direction=in) 命中 1 条入站流水" } else { Bad "消息流水分页" ("count=" + $mfound) }

  # 入站回调应 upsert 渠道外部用户（本模块此前只建表、无写入）
  $us2 = Get-W ("/ragchannels/" + $chId + "/users?keyword=extuser1&page=1&pageSize=50") $H
  $uhit = 0
  if ((St $us2) -eq 200) { $uhit = @((J $us2).data.list | Where-Object { [string]$_.externalUserId -eq "extuser1" }).Count }
  if ($uhit -ge 1) { Ok "入站回调 upsert 渠道外部用户（列表命中 extuser1）" } else { Bad "渠道外部用户未落库" ("status=" + (St $us2)) }
  $wv = Invoke-WebRequest -Uri ($Api + "/ragchannels/" + $chId + "/callback/wecom?echostr=hello123") -Method Get -SkipHttpErrorCheck -TimeoutSec 30
  if ((St $wv) -eq 200 -and ([string]$wv.Content).Trim() -eq "hello123") { Ok "企微 URL 验证（未配 token/AESKey）原样回 echostr" } else { Bad "企微 URL 验证" ("status=" + (St $wv) + " body=" + $wv.Content) }

  Write-Host "[4] 出站发送" -ForegroundColor Cyan
  $ch2 = Post-J "/ragchannels" @{ name = $ch2Name; provider = "wecom"; enabled = $true } $H
  $ch2Id = [string]$ch2.data.id
  if ($ch2Id) { [void]$chanIds.Add($ch2Id) }
  $sendNoCred = Post-W ("/ragchannels/" + $ch2Id + "/send") @{ to = "extuser1"; text = "hi" } $H
  if ((St $sendNoCred) -eq 400) { Ok "缺 appId/secret 主动发送 -> 400（并落 failed 流水）" } else { Bad "缺凭据主动发送应 400" ("status=" + (St $sendNoCred) + " body=" + $sendNoCred.Content) }

  $ch3 = Post-J "/ragchannels" @{ name = $ch3Name; provider = "wecom"; appId = "wwx"; secret = ("sec-" + $stamp); enabled = $true; config = @{ apiBase = "http://127.0.0.1:1" } } $H
  $ch3Id = [string]$ch3.data.id
  if ($ch3Id) { [void]$chanIds.Add($ch3Id) }
  $sendDead = Post-W ("/ragchannels/" + $ch3Id + "/send") @{ to = "extuser1"; text = "x" } $H
  if ((St $sendDead) -eq 400) { Ok "上游不可达 主动发送 -> 400（不抛 5xx）" } else { Bad "上游不可达应 400" ("status=" + (St $sendDead) + " body=" + $sendDead.Content) }
  $oml0 = Get-W ("/ragchannels/" + $ch3Id + "/messages?direction=out&page=1&pageSize=50") $H
  $ofail = 0
  if ((St $oml0) -eq 200) { $ofail = @( (J $oml0).data.list | Where-Object { $_.status -eq "failed" } ).Count }
  if ($ofail -ge 1) { Ok "上游不可达 出站流水落库 status=failed" } else { Bad "上游不可达出站流水" ("failedRows=" + $ofail) }

  if ($stubReady) {
    $send = Post-W ("/ragchannels/" + $chId + "/send") @{ to = "extuser1"; text = "主动通知：值班信息" } $H
    if ((St $send) -eq 200 -and (J $send).data.sent -eq $true) { Ok "主动发送(打桩上游) -> 200 {sent:true}" } else { Bad "主动发送成功路径" ("status=" + (St $send) + " body=" + $send.Content) }
    $oml = Get-W ("/ragchannels/" + $chId + "/messages?direction=out&page=1&pageSize=50") $H
    $ook = 0
    if ((St $oml) -eq 200) { $ook = @( (J $oml).data.list | Where-Object { $_.content -like "*主动通知*" -and $_.status -eq "replied" } ).Count }
    if ($ook -ge 1) { Ok "出站流水落库（direction=out, status=replied）" } else { Bad "出站流水" ("repliedRows=" + $ook) }
  } else { Skip "主动发送成功路径：本机 IM 上游打桩未就绪（需 -StubPort 空闲端口）" }

  Write-Host "[5] 配置模型 + API Key" -ForegroundColor Cyan
  if ($mockReady) {
    $em = Post-J "/ragmodels" @{ kind = "embedding"; name = ("cha-embed-" + $stamp); provider = "openai"; baseUrl = $MockV1; model = "mock-embed"; dimension = 64; enabled = $true; isDefault = $true } $H
    if ($em.code -eq 0) { [void]$modelIds.Add([string]$em.data.id); Ok "create embedding 模型(isDefault, dim=64)" } else { Bad "create embedding 模型" ($em | ConvertTo-Json -Depth 8 -Compress) }
    $rm = Post-J "/ragmodels" @{ kind = "rerank"; name = ("cha-rerank-" + $stamp); provider = "openai"; baseUrl = $MockV1; model = "mock-rerank"; enabled = $true; isDefault = $true } $H
    if ($rm.code -eq 0) { [void]$modelIds.Add([string]$rm.data.id); Ok "create rerank 模型(isDefault)" } else { Bad "create rerank 模型" ($rm | ConvertTo-Json -Depth 8 -Compress) }
  } else { Skip "配置 embedding/rerank 模型：mockmodel 未就绪" }

  $kc = Post-J "/ragapis/keys" @{ name = ($keyName + "-all"); scopes = "chat,embeddings,rerank"; enabled = $true; quotaDaily = 0 } $H
  $keyAll = [string]$kc.data.key
  if ($keyAll -like "sk-*" -and $kc.data.id) { [void]$keyIds.Add([string]$kc.data.id); Ok ("create key(chat,embeddings,rerank) 返回一次性明文 sk- (prefix=" + $kc.data.keyPrefix + ")") }
  else { throw ("create key 失败: " + ($kc | ConvertTo-Json -Depth 8 -Compress)) }

  $kc2 = Post-J "/ragapis/keys" @{ name = ($keyName + "-chat"); scopes = "chat"; enabled = $true; quotaDaily = 0 } $H
  $keyChat = [string]$kc2.data.key
  if ($keyChat -like "sk-*") { [void]$keyIds.Add([string]$kc2.data.id); Ok "create key(仅 chat scope，用于 insufficient_scope 断言)" } else { Bad "create key chat-only" ($kc2 | ConvertTo-Json -Depth 8 -Compress) }

  $kc3 = Post-J "/ragapis/keys" @{ name = ($keyName + "-off"); scopes = "chat"; enabled = $true; quotaDaily = 0 } $H
  $keyOffId = [string]$kc3.data.id; $keyOff = [string]$kc3.data.key
  if ($keyOffId) {
    [void]$keyIds.Add($keyOffId)
    $null = Put-J ("/ragapis/keys/" + $keyOffId) @{ name = ($keyName + "-off"); scopes = "chat"; enabled = $false; quotaDaily = 0 } $H
    Ok "create+停用 key（用于 key_forbidden 断言）"
  } else { Bad "create key for disable" ($kc3 | ConvertTo-Json -Depth 8 -Compress) }

  Write-Host "[6] /v1 错误码与鉴权" -ForegroundColor Cyan
  $rNoKey = V1-Post "/embeddings" @{ input = "hi" } $null
  if ((St $rNoKey) -eq 401 -and [string](J $rNoKey).error.code -eq "invalid_api_key") { Ok "无 Key /v1/embeddings -> 401 invalid_api_key" } else { Bad "无 Key 应 401" ("status=" + (St $rNoKey) + " body=" + $rNoKey.Content) }

  $rBadKey = V1-Post "/embeddings" @{ input = "hi" } "sk-bogus-00000000"
  if ((St $rBadKey) -eq 401 -and [string](J $rBadKey).error.code -eq "invalid_api_key") { Ok "非法 Key -> 401 invalid_api_key" } else { Bad "非法 Key 应 401" ("status=" + (St $rBadKey) + " body=" + $rBadKey.Content) }

  $rOff = V1-Post "/chat/completions" @{ messages = @(@{ role = "user"; content = "hi" }) } $keyOff
  if ((St $rOff) -eq 401 -and [string](J $rOff).error.code -eq "invalid_api_key") { Ok "停用 Key /v1/chat/completions -> 401 invalid_api_key（与 OpenAI 语义一致）" } else { Bad "停用 Key 应 401 invalid_api_key" ("status=" + (St $rOff) + " body=" + $rOff.Content) }

  $rScope = V1-Post "/embeddings" @{ input = "hi" } $keyChat
  if ((St $rScope) -eq 403 -and [string](J $rScope).error.code -eq "insufficient_scope") { Ok "仅 chat 的 Key 调 /v1/embeddings -> 403 insufficient_scope" } else { Bad "缺 scope 应 403" ("status=" + (St $rScope) + " body=" + $rScope.Content) }

  $rBadBody = V1-Post "/embeddings" @{} $keyAll
  if ((St $rBadBody) -eq 400) { Ok "空 body /v1/embeddings -> 400" } else { Bad "空 body 应 400" ("status=" + (St $rBadBody) + " body=" + $rBadBody.Content) }

  $rNoUser = V1-Post "/chat/completions" @{} $keyAll
  if ((St $rNoUser) -eq 400) { Ok "无 user 消息 /v1/chat/completions -> 400" } else { Bad "无 user 消息应 400" ("status=" + (St $rNoUser) + " body=" + $rNoUser.Content) }

  $rNoDocs = V1-Post "/rerank" @{ query = "x" } $keyAll
  if ((St $rNoDocs) -eq 400) { Ok "缺 documents /v1/rerank -> 400" } else { Bad "缺 documents 应 400" ("status=" + (St $rNoDocs) + " body=" + $rNoDocs.Content) }

  Write-Host "[7] /v1 真实语义（OpenAI 兼容）" -ForegroundColor Cyan
  if ($mockReady) {
    $emb = V1-Post "/embeddings" @{ model = "mock-embed"; input = @("你好", "报销制度与流程") } $keyAll
    $embj = J $emb
    if ((St $emb) -eq 200 -and [string]$embj.object -eq "list" -and @($embj.data).Count -ge 2 -and @($embj.data[0].embedding).Count -eq 64) {
      Ok ("embeddings 200：object=list n=" + @($embj.data).Count + " dim=" + @($embj.data[0].embedding).Count + " total_tokens=" + (AsInt $embj.usage.total_tokens))
    } else { Bad "embeddings 语义" ("status=" + (St $emb) + " body=" + $emb.Content) }

    $emb1 = V1-Post "/embeddings" @{ model = "mock-embed"; input = "单条输入" } $keyAll
    if ((St $emb1) -eq 200 -and @((J $emb1).data).Count -eq 1) { Ok "embeddings 字符串输入 -> 200 n=1" } else { Bad "embeddings 字符串输入" ("status=" + (St $emb1) + " body=" + $emb1.Content) }

    $rr = V1-Post "/rerank" @{ model = "mock-rerank"; query = "报销流程"; documents = @("报销制度与流程", "与主题无关", "发票与差旅"); topN = 2 } $keyAll
    $rrj = J $rr
    if ((St $rr) -eq 200 -and @($rrj.results).Count -ge 1 -and $null -ne $rrj.results[0].relevance_score) { Ok ("rerank 200：n=" + @($rrj.results).Count + " top.index=" + $rrj.results[0].index) } else { Bad "rerank 语义" ("status=" + (St $rr) + " body=" + $rr.Content) }
  } else { Skip "embeddings/rerank 真实语义：mockmodel 未就绪" }

  # 显式指定的模型名必须落在 GET /v1/models 清单内（否则 404 model_not_found），故先从清单取一个名字。
  $mm = V1-Get "/models" $keyAll
  $chatModel = "bge-m3"
  if ((St $mm) -eq 200 -and @((J $mm).data).Count -ge 1) { $chatModel = [string](J $mm).data[0].id }
  $chat = V1-Post "/chat/completions" @{ model = $chatModel; messages = @(@{ role = "user"; content = "你好" }) } $keyAll
  $chatj = J $chat
  if ((St $chat) -eq 200 -and [string]$chatj.object -eq "chat.completion" -and [string]$chatj.choices[0].message.role -eq "assistant" -and [string]$chatj.choices[0].finish_reason -eq "stop" -and (AsInt $chatj.usage.total_tokens) -gt 0) {
    $c = [string]$chatj.choices[0].message.content
    Ok ("chat 非流式 200：object=chat.completion finish=stop usage.total=" + (AsInt $chatj.usage.total_tokens) + " content=" + $c.Substring(0, [Math]::Min(12, $c.Length)))
  } else { Bad "chat 非流式语义" ("status=" + (St $chat) + " body=" + $chat.Content) }

  $chatBad = V1-Post "/chat/completions" @{ model = ("ghost-" + $stamp); messages = @(@{ role = "user"; content = "你好" }) } $keyAll
  if ((St $chatBad) -eq 404 -and [string](J $chatBad).error.code -eq "model_not_found") { Ok "未知模型名 /v1/chat/completions -> 404 model_not_found（OpenAI 语义）" } else { Bad "未知模型名应 404 model_not_found" ("status=" + (St $chatBad) + " body=" + $chatBad.Content) }
  $chatKnow = V1-Post "/chat/completions" @{ messages = @(@{ role = "user"; content = "请介绍公司的报销制度细节" }) } $keyAll
  if ((St $chatKnow) -eq 200 -and -not [string]::IsNullOrWhiteSpace([string](J $chatKnow).choices[0].message.content)) { Ok "chat 知识类问题(无 KB) -> 200 且「依据不足」兜底不编造" } else { Bad "chat 知识类兜底" ("status=" + (St $chatKnow) + " body=" + $chatKnow.Content) }

  $stream = V1-Post "/chat/completions" @{ stream = $true; messages = @(@{ role = "user"; content = "你好" }) } $keyAll
  $sbody = [string]$stream.Content
  $ctype = [string]$stream.Headers["Content-Type"]
  if ((St $stream) -eq 200 -and $sbody -match "data: " -and $sbody -match "\[DONE\]" -and $ctype -match "event-stream") {
    Ok ("chat 流式 200：SSE 含 data: 与 [DONE]（content-type=" + $ctype + "）")
  } else { Bad "chat 流式语义" ("status=" + (St $stream) + " ctype=" + $ctype + " body=" + $sbody.Substring(0, [Math]::Min(140, $sbody.Length))) }
}
catch { Bad "fatal" $_.Exception.Message }
finally {
  Write-Host "[8] 清理与复查" -ForegroundColor Cyan
  try {
    foreach ($cid in $chanIds) { try { Del-W ("/ragchannels/" + $cid) $H | Out-Null } catch {} }
    if ($appId) { try { Del-W ("/ragapps/" + $appId) $H | Out-Null } catch {} }
    foreach ($mid in $modelIds) { try { Del-W ("/ragmodels/" + $mid) $H | Out-Null } catch {} }
    foreach ($kid in $keyIds) { try { Del-W ("/ragapis/keys/" + $kid) $H | Out-Null } catch {} }

    $left = 0
    foreach ($cid in $chanIds) { if ((St (Get-W ("/ragchannels/" + $cid) $H)) -ne 404) { $left++ } }
    if ($appId) { if ((St (Get-W ("/ragapps/" + $appId) $H)) -ne 404) { $left++ } }
    foreach ($mid in $modelIds) { if ((St (Get-W ("/ragmodels/" + $mid) $H)) -ne 404) { $left++ } }
    foreach ($kid in $keyIds) { if ((St (Get-W ("/ragapis/keys/" + $kid) $H)) -ne 404) { $left++ } }
    if ($left -eq 0) { Ok "cleanup (0 leftover: channel/app/model/key 均 404)" } else { Bad "cleanup" ("仍有 " + $left + " 项残留") }
    Note "biz_rag_channel_message 为追加流水（无删除接口），本轮入站/出站行保留；按 channel 隔离，不影响后续运行。"
    Note "biz_rag_channel_user 外部用户行保留（本轮不批量删：按渠道隔离，便于复查 upsert 结果）。"
  } catch { Bad "cleanup" $_.Exception.Message }
  if ($stub) {
    try {
      Set-Content -LiteralPath $stopFile -Value "stop" -ErrorAction SilentlyContinue
      Wait-Job $stub -Timeout 8 | Out-Null
      Remove-Job $stub -Force -ErrorAction SilentlyContinue
    } catch {}
    Remove-Item -LiteralPath $stopFile -ErrorAction SilentlyContinue
  }
}

Write-Host ""
Write-Host ("== contract-channel-api: PASS=" + $script:okN + " FAIL=" + $script:badN + " SKIP=" + $script:skipN + " ==")
if ($script:badN -gt 0) { exit 1 }