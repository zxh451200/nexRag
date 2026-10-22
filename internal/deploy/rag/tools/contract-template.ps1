# contract-template.ps1 —— 场景模板 + 「三步向导」后端 端到端契约（真实后端 + 真实 MySQL）。
# 覆盖：GET /ragapps/templates 列内置模板；POST /ragapps/templates/:key/apply 一键建库+建应用（可发布）；
#   复用已有知识库时不重复建库；未知模板 key 400；完成后清理 0 残留。
# 前置：nexadmin-server 在 -BaseUrl 运行（无需 mockmodel）。
# 用法：pwsh -NoProfile -File internal/deploy/rag/tools/contract-template.ps1 [-BaseUrl http://127.0.0.1:18080]
param(
  [string]$BaseUrl = "http://127.0.0.1:18080",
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
$login = Req POST "$Api/auth/login" @{ type = "password"; username = $User; password = $Pass } $null
if ($login.Status -ne 200) { throw "登录失败: " + $login.Raw }
$H = @{ Authorization = "Bearer " + $login.Json.data.accessToken }
Ok "login"

$ts = Get-Date -Format "MMddHHmmss"
$pub1 = $null; $app1 = $null; $app2 = $null; $kb1 = $null
try {
  Write-Host "[1] 场景模板目录" -ForegroundColor Cyan
  $tl = Req GET "$Api/ragapps/templates" $null $H
  if ($tl.Status -ne 200 -or -not $tl.Json.data) { Bad "GET /ragapps/templates 200" $tl.Raw; throw "templates unavailable" }
  $tpls = @($tl.Json.data)
  if ($tpls.Count -ge 6) { Ok ("模板数 = " + $tpls.Count + "（>=6）") } else { Bad "模板数应 >=6" ([string]$tpls.Count) }
  $keys = @($tpls | ForEach-Object { $_.key })
  $uniq = @($keys | Sort-Object -Unique)
  if ($uniq.Count -eq $keys.Count) { Ok "模板 key 唯一" } else { Bad "模板 key 应唯一" ([string]$keys.Count + " vs " + [string]$uniq.Count) }
  if ($keys -contains "customer-service") { Ok "含 customer-service（客服）" } else { Bad "应含 customer-service" ($keys -join ",") }

  Write-Host "[2] 按模板一键建库 + 建应用（含发布）" -ForegroundColor Cyan
  $kbName = "契约模板库-" + $ts
  $appName = "契约模板应用-" + $ts
  $ap = Req POST "$Api/ragapps/templates/customer-service/apply" @{ kbName = $kbName; appName = $appName; publish = $true } $H
  if ($ap.Status -eq 200 -and $ap.Json.data.appId -and $ap.Json.data.kbId) { Ok ("apply 200：app=" + $ap.Json.data.appId + " kb=" + $ap.Json.data.kbId) } else { Bad "apply 应 200 且返回 appId/kbId" ([string]$ap.Status + " " + $ap.Raw) }
  $app1 = [string]$ap.Json.data.appId; $kb1 = [string]$ap.Json.data.kbId
  if ($ap.Json.data.publish -and $ap.Json.data.publish.url) { $pub1 = $ap.Json.data.publish; Ok ("已发布：url=" + $ap.Json.data.publish.url) } else { Bad "publish=true 应返回发布链接" ([string]$ap.Status + " " + $ap.Raw) }
  if ([string]$ap.Json.data.kbName -eq $kbName) { Ok "知识库名生效" } else { Bad "知识库名应为 " $kbName }

  Write-Host "[3] 落地的应用 / 知识库 / 发布可查" -ForegroundColor Cyan
  $ga = Req GET "$Api/ragapps/$app1" $null $H
  if ($ga.Status -eq 200 -and $ga.Json.data.mode -eq "simple") { Ok "应用 mode=simple" } else { Bad "应用应 mode=simple" ([string]$ga.Status + " " + $ga.Raw) }
  if (@($ga.Json.data.kbIds) -contains $kb1) { Ok "应用已绑定该知识库" } else { Bad "应用 kbIds 应含 " $kb1 }
  if ([int]$ga.Json.data.topk -gt 0) { Ok ("应用 topk=" + $ga.Json.data.topk) } else { Bad "应用 topk 应 >0" ([string]$ga.Json.data.topk) }
  if ($ga.Json.data.systemPrompt) { Ok "应用已带模板系统提示词" } else { Bad "应用应带系统提示词" "empty" }
  $gk = Req GET "$Api/ragkbs/$kb1" $null $H
  if ($gk.Status -eq 200) { Ok "知识库已建（GET /ragkbs/:id 200）" } else { Bad "知识库应存在" ([string]$gk.Status + " " + $gk.Raw) }
  $pl = Req GET "$Api/ragapps/$app1/publishes" $null $H
  if ($pl.Status -eq 200 -and @($pl.Json.data).Count -ge 1) { Ok ("发布记录数 = " + @($pl.Json.data).Count) } else { Bad "应有发布记录" ([string]$pl.Status + " " + $pl.Raw) }

  Write-Host "[4] 复用已有知识库（不重复建库）" -ForegroundColor Cyan
  $ap2 = Req POST "$Api/ragapps/templates/hr/apply" @{ kbId = $kb1; appName = ("契约复用应用-" + $ts); publish = $false } $H
  if ($ap2.Status -eq 200 -and [string]$ap2.Json.data.kbId -eq $kb1) { Ok "apply#2 复用同一知识库" } else { Bad "apply#2 应复用 kbId" ([string]$ap2.Status + " " + $ap2.Raw) }
  $app2 = [string]$ap2.Json.data.appId
  if ($app2 -and $app2 -ne $app1) { Ok "apply#2 生成新应用" } else { Bad "apply#2 应生成不同的 appId" ([string]$app2) }
  if (-not $ap2.Json.data.publish) { Ok "publish=false 不产生发布" } else { Bad "publish=false 不应发布" "unexpected" }

  Write-Host "[5] 反例：未知模板 key 应 400" -ForegroundColor Cyan
  $bad = Req POST "$Api/ragapps/templates/no-such-template/apply" @{ appName = "x" } $H
  if ($bad.Status -eq 400) { Ok "未知 key -> 400" } else { Bad "未知 key 应 400" ([string]$bad.Status + " " + $bad.Raw) }
}
finally {
  if ($pub1 -and $pub1.id) { Req DELETE "$Api/ragapps/publishes/$($pub1.id)" $null $H | Out-Null }
  if ($app1) { Req DELETE "$Api/ragapps/$app1" $null $H | Out-Null }
  if ($app2) { Req DELETE "$Api/ragapps/$app2" $null $H | Out-Null }
  if ($kb1) { Req DELETE "$Api/ragkbs/$kb1" $null $H | Out-Null }
  $chk1 = Req GET "$Api/ragapps/$app1" $null $H
  $chk2 = Req GET "$Api/ragkbs/$kb1" $null $H
  if ($chk1.Status -ne 200 -and $chk2.Status -ne 200) { Ok "清理后 app / kb 均不存在（0 残留）" } else { Bad "清理后应 0 残留" ([string]$chk1.Status + "/" + [string]$chk2.Status) }
}

Write-Host ""
Write-Host ("== contract-template: PASS=" + $script:okN + " FAIL=" + $script:badN + " ==")
if ($script:badN -gt 0) { exit 1 }
exit 0
