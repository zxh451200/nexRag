# smoke-all.ps1 —— 一键全绿冒烟：构建并拉起 nexadmin-server + mockmodel，依次跑
#   e2e-smoke.ps1（端到端能力）、contract-with-models.ps1 -Full（对外 API 契约 20/0 + 语音 6/0）、
#   check-pages.ps1（前端逐页就绪度静态审计），跑完自动停进程并汇总。
#   另含数十组端到端契约（dag/archive/trigger/sync/quota/batch/app-model/ragapi-admin/acl/chat/channel-api/
#   ops/lifecycle/objstore/maintenance/crypto/backup-enc/graph/office/sdk/model-vendors/channel-im/workbench/
#   whitelabel/webhook-sign/mention/ticket-loop …）、check-pages 静态审计与 license-audit 许可体检；
#   组数以运行末尾汇总的 `results` 为准（本注释不再写死数量，避免增删契约后过期）。
#   三处检索出口（ragkb.Retrieve / ragpipeline.retrieveFused / ragorch knowledge-retrieval）现各自独立断言：入口分别落在 contract-lifecycle / contract-smoke / contract-dag。
#
# 前置：本机 MySQL（config/config.yaml 已指向）、go、pwsh7、node。无需 Docker / 无需外部大模型。
# 用法：pwsh -File internal/deploy/rag/tools/smoke-all.ps1 [-ServerPort 18080] [-MockPort 19090] [-NoBuild]
param(
  [int]$ServerPort = 18080,
  [int]$MockPort   = 19090,
  [switch]$NoBuild,
  [switch]$WithPages
)
$ErrorActionPreference = "Stop"
$root = (Resolve-Path (Join-Path $PSScriptRoot "..\..\..\..")).Path
$ServerExe = Join-Path $env:TEMP "nexadmin-server.exe"
$MockExe   = Join-Path $env:TEMP "mockmodel.exe"
$Base = "http://127.0.0.1:$ServerPort"
$Mock = "http://127.0.0.1:$MockPort"
$script:results = @()

function Wait-Http($url, $seconds) {
  $deadline = (Get-Date).AddSeconds($seconds)
  while ((Get-Date) -lt $deadline) {
    try { $r = Invoke-WebRequest -Uri $url -SkipHttpErrorCheck -TimeoutSec 3; if ($r -and [int]$r.StatusCode -ge 200 -and [int]$r.StatusCode -lt 300) { return $true } } catch {}
    Start-Sleep -Milliseconds 700
  }
  return $false
}
function Stop-Named($name) {
  Get-Process -Name $name -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
}

Write-Host "=== 0. 构建 ===" -ForegroundColor Cyan
if (-not $NoBuild) {
  Push-Location $root
  try {
    go build -o $ServerExe ./cmd/server;   if ($LASTEXITCODE -ne 0) { throw "构建 server 失败" }
    go build -o $MockExe   ./internal/deploy/rag/tools/mockmodel; if ($LASTEXITCODE -ne 0) { throw "构建 mockmodel 失败" }
  } finally { Pop-Location }
}
Write-Host ("  server: " + $ServerExe)
Write-Host ("  mockmodel: " + $MockExe)
# 环境体检：MySQL 的 wait_timeout 太小（phpStudy 默认 120s）会让空闲连接被服务端杀掉，
# 框架连接池（core/database，30 分钟生命周期）复用到死连接就会偶发 `invalid connection` -> 500
# （典型：GET /menus/mine、GET /jobs …）。这里只在能拿到 mysql 客户端时给一句提示，不阻断。
$mysqlExe = if ($env:NEXRAG_MYSQL_EXE) { $env:NEXRAG_MYSQL_EXE }
  elseif (Test-Path 'D:\chengxu\phpstudy_pro\Extensions\MySQL8.0.12\bin\mysql.exe') { 'D:\chengxu\phpstudy_pro\Extensions\MySQL8.0.12\bin\mysql.exe' }
  else { (Get-Command mysql -ErrorAction SilentlyContinue).Source }
if ($mysqlExe) {
  try {
    $wtRaw = & $mysqlExe --host=127.0.0.1 --port=3306 --user=root --password=123456 --protocol=tcp -N -B -e "SHOW GLOBAL VARIABLES LIKE 'wait_timeout'" 2>$null
    $wtv = [int]((($wtRaw | Select-Object -Last 1) -split '\s+')[-1])
    if ($wtv -gt 0 -and $wtv -lt 300) {
      Write-Host ("  [WARN] MySQL wait_timeout=" + $wtv + "s 偏小：空闲连接会被服务端关闭，框架连接池复用死连接会偶发 500（invalid connection）。建议 SET GLOBAL wait_timeout=28800 并写入 my.ini。") -ForegroundColor Yellow
    } else {
      Write-Host ("  [env] MySQL wait_timeout=" + $wtv + "s")
    }
  } catch { }
}

Stop-Named "nexadmin-server"; Stop-Named "mockmodel"; Start-Sleep -Seconds 1
try {
  Write-Host "`n=== 1. 启动 mockmodel ($Mock) ===" -ForegroundColor Cyan
  Start-Process -FilePath $MockExe -WindowStyle Hidden -ArgumentList '-addr',("127.0.0.1:" + $MockPort),'-dim','64' -RedirectStandardOutput (Join-Path $env:TEMP "smoke-mock.out.log") -RedirectStandardError (Join-Path $env:TEMP "smoke-mock.err.log")
  if (-not (Wait-Http "$Mock/health" 90)) { Write-Host "  [diag] smoke-mock.err.log 末尾：" -ForegroundColor Yellow; Get-Content (Join-Path $env:TEMP "smoke-mock.err.log") -ErrorAction SilentlyContinue | Select-Object -Last 20; throw "mockmodel 未就绪" }
  Write-Host "  mockmodel up"

  Write-Host "`n=== 2. 启动 nexadmin-server ($Base) ===" -ForegroundColor Cyan
  $env:NEXADMIN_SERVER_PORT = "$ServerPort"
  # 对象存储（本地实现）：让「文档落对象存储 + /download 回源」也被真实覆盖（纯本地目录，零外部依赖）。
  if (-not $env:NEXRAG_OBJSTORE_KIND) { $env:NEXRAG_OBJSTORE_KIND = "local" }
  if (-not $env:NEXRAG_OBJSTORE_LOCAL_DIR) { $env:NEXRAG_OBJSTORE_LOCAL_DIR = (Join-Path $root "data\objects") }
  Start-Process -FilePath $ServerExe -WorkingDirectory $root -WindowStyle Hidden -RedirectStandardOutput (Join-Path $env:TEMP "smoke-server.out.log") -RedirectStandardError (Join-Path $env:TEMP "smoke-server.err.log")
  # 就绪探针用框架真实健康端点 /healthz（core/health.go 注册，不在 /api/v1 下）；此前探 /api/v1/health 会拿到 404，`-SkipHttpErrorCheck` 把 404 也当就绪，属「假就绪」。
  if (-not (Wait-Http "$Base/healthz" 180)) { Write-Host "  [diag] smoke-server.err.log 末尾：" -ForegroundColor Yellow; Get-Content (Join-Path $env:TEMP "smoke-server.err.log") -ErrorAction SilentlyContinue | Select-Object -Last 20; throw "nexadmin-server 未就绪" }
  Write-Host "  server up"

  Write-Host "`n=== 3. e2e-smoke.ps1 ===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "e2e-smoke.ps1") -BaseUrl $Base
  $script:results += [pscustomobject]@{ Name = "e2e-smoke"; Exit = $LASTEXITCODE }

  Write-Host "`n=== 4. contract-with-models.ps1 -Full ===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-with-models.ps1") -BaseUrl $Base -MockUrl $Mock -Full
  $script:results += [pscustomobject]@{ Name = "contract(with-models+voice+smoke)"; Exit = $LASTEXITCODE }

  Write-Host "`n=== 4b. contract-dag.ps1 ===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-dag.ps1") -BaseUrl $Base -MockUrl $Mock
  $script:results += [pscustomobject]@{ Name = "contract-dag"; Exit = $LASTEXITCODE }

  Write-Host "`n=== 4c. contract-archive.ps1 ===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-archive.ps1") -BaseUrl $Base
  $script:results += [pscustomobject]@{ Name = "contract-archive"; Exit = $LASTEXITCODE }

  Write-Host "`n=== 4d. contract-trigger.ps1 ===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-trigger.ps1") -BaseUrl $Base
  $script:results += [pscustomobject]@{ Name = "contract-trigger"; Exit = $LASTEXITCODE }

  Write-Host "`n=== 4e. contract-sync.ps1 ===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-sync.ps1") -BaseUrl $Base -MockUrl $Mock
  $script:results += [pscustomobject]@{ Name = "contract-sync"; Exit = $LASTEXITCODE }

  Write-Host "`n=== 4f. contract-quota.ps1 ===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-quota.ps1") -BaseUrl $Base -MockUrl $Mock
  $script:results += [pscustomobject]@{ Name = "contract-quota"; Exit = $LASTEXITCODE }

  Write-Host "`n=== 4g. contract-batch.ps1 ===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-batch.ps1") -BaseUrl $Base -MockUrl $Mock
  $script:results += [pscustomobject]@{ Name = "contract-batch"; Exit = $LASTEXITCODE }

  Write-Host "`n=== 4h. contract-app-model.ps1 ===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-app-model.ps1") -BaseUrl $Base -MockUrl $Mock
  $script:results += [pscustomobject]@{ Name = "contract-app-model"; Exit = $LASTEXITCODE }

  Write-Host "`n=== 4i. contract-ragapi-admin.ps1 ===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-ragapi-admin.ps1") -BaseUrl $Base -MockUrl $Mock
  $script:results += [pscustomobject]@{ Name = "contract-ragapi-admin"; Exit = $LASTEXITCODE }
  Write-Host "`n=== 4j. contract-acl.ps1 ===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-acl.ps1") -BaseUrl $Base
  $script:results += [pscustomobject]@{ Name = "contract-acl"; Exit = $LASTEXITCODE }

  Write-Host "`n=== 4k. contract-chat.ps1 ===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-chat.ps1") -BaseUrl $Base
  $script:results += [pscustomobject]@{ Name = "contract-chat"; Exit = $LASTEXITCODE }

  Write-Host "`n=== 4l. contract-channel-api.ps1 ===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-channel-api.ps1") -BaseUrl $Base -MockUrl $Mock
  $script:results += [pscustomobject]@{ Name = "contract-channel-api"; Exit = $LASTEXITCODE }


  Write-Host "`n=== 4m. contract-ops.ps1 ===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-ops.ps1") -BaseUrl $Base
  $script:results += [pscustomobject]@{ Name = "contract-ops"; Exit = $LASTEXITCODE }
  Write-Host "`n=== 4n. contract-lifecycle.ps1 ===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-lifecycle.ps1") -BaseUrl $Base -MockUrl $Mock
  $script:results += [pscustomobject]@{ Name = "contract-lifecycle"; Exit = $LASTEXITCODE }
  Write-Host "`n=== 4o. contract-objstore.ps1 ===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-objstore.ps1") -BaseUrl $Base -MockUrl $Mock
  $script:results += [pscustomobject]@{ Name = "contract-objstore"; Exit = $LASTEXITCODE }
  Write-Host "`n=== 4p. contract-objstore-s3.ps1（真实 S3 端点：mockmodel path-style S3 + 预签名下载 + 删除贯通）===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-objstore-s3.ps1") -ServerExe $ServerExe -MockUrl $Mock
  $script:results += [pscustomobject]@{ Name = "contract-objstore-s3"; Exit = $LASTEXITCODE }
  Write-Host "`n=== 4q. contract-maintenance.ps1（面板化运维：备份/恢复/重建索引/清缓存/状态）===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-maintenance.ps1") -BaseUrl $Base
  $script:results += [pscustomobject]@{ Name = "contract-maintenance"; Exit = $LASTEXITCODE }
  Write-Host "`n=== 4r. contract-crypto.ps1（国密：SM2/SM3/SM4 状态与自检 + config 落库走 SM4-GCM + 打码）===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-crypto.ps1") -ServerExe $ServerExe -ServerPort 18083
  $script:results += [pscustomobject]@{ Name = "contract-crypto"; Exit = $LASTEXITCODE }
  Write-Host "`n=== 4s. contract-backup-enc.ps1（备份落盘加密：SM4-GCM 密文核验 / 明文兼容恢复 / 篡改拒绝）===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-backup-enc.ps1") -ServerExe $ServerExe
  $script:results += [pscustomobject]@{ Name = "contract-backup-enc"; Exit = $LASTEXITCODE }
  Write-Host "`n=== 4t. contract-redis.ps1（真实 Redis/Valkey：限流计数落 Redis + 不可达即失败）===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-redis.ps1") -ServerExe $ServerExe -Port 18084
  $script:results += [pscustomobject]@{ Name = "contract-redis"; Exit = $LASTEXITCODE }
  Write-Host "`n=== 4u. contract-ocr.ps1（图片文档 OCR 入库：kind=ocr/回退 llm -> 多模态 chat）===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-ocr.ps1") -BaseUrl $Base -MockUrl $Mock
  $script:results += [pscustomobject]@{ Name = "contract-ocr"; Exit = $LASTEXITCODE }
  Write-Host "`n=== 4v. contract-sso.ps1（第三方 OIDC 客户端链路：本地最小 testidp 真握手 + 坏签名/过期必须被拒）===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-sso.ps1") -BaseUrl $Base
  $script:results += [pscustomobject]@{ Name = "contract-sso"; Exit = $LASTEXITCODE }
  Write-Host "`n=== 4w. contract-template.ps1（场景模板 + 三步向导后端：列表 / 一键建库建应用 / 复用库 / 未知 key 拒绝）===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-template.ps1") -BaseUrl $Base
  $script:results += [pscustomobject]@{ Name = "contract-template"; Exit = $LASTEXITCODE }
  Write-Host "`n=== 4x. contract-trace.ps1（请求 ID 中间件：业务路由透传 / 自动生成 / 非法替换 + public 路由）===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "contract-trace.ps1") -BaseUrl $Base
  $script:results += [pscustomobject]@{ Name = "contract-trace"; Exit = $LASTEXITCODE }
  if (Get-Command node -ErrorAction SilentlyContinue) {
    Write-Host "`n=== 4y. contract-doctext.mjs（文档正文留存 / OCR 校对 / 重新入库 + 数据源同步间隔）===" -ForegroundColor Cyan
    $env:NEXRAG_BASE = $Base
    node (Join-Path $PSScriptRoot "contract-doctext.mjs")
    $script:results += [pscustomobject]@{ Name = "contract-doctext"; Exit = $LASTEXITCODE }
    Write-Host "`n=== 4z. contract-multi-image.mjs（多图 OCR 合成文档）===" -ForegroundColor Cyan
    if (-not $env:NEXRAG_MOCK_URL) { $env:NEXRAG_MOCK_URL = "http://127.0.0.1:$MockPort" }
    node (Join-Path $PSScriptRoot "contract-multi-image.mjs")
    $script:results += [pscustomobject]@{ Name = "contract-multi-image"; Exit = $LASTEXITCODE }
    Write-Host "`n=== 4aa. contract-reindex-async.mjs（异步重建索引：22 篇 > 同步上限 20）===" -ForegroundColor Cyan
    $env:NEXRAG_BASE = $Base
    node (Join-Path $PSScriptRoot "contract-reindex-async.mjs")
    $script:results += [pscustomobject]@{ Name = "contract-reindex-async"; Exit = $LASTEXITCODE }
    Write-Host "`n=== 4ac. contract-pdf-scan.mjs（PDF 扫描件内嵌 JPEG 页图 OCR 入库）===" -ForegroundColor Cyan
    if (-not $env:NEXRAG_MOCK_URL) { $env:NEXRAG_MOCK_URL = "http://127.0.0.1:$MockPort" }
    node (Join-Path $PSScriptRoot "contract-pdf-scan.mjs")
    $script:results += [pscustomobject]@{ Name = "contract-pdf-scan"; Exit = $LASTEXITCODE }
    Write-Host "`n=== 4ad. contract-answer-trace.mjs（回答级链路 trace：SSE done + 会话详情持久化）===" -ForegroundColor Cyan
    $env:NEXRAG_BASE = $Base
    node (Join-Path $PSScriptRoot "contract-answer-trace.mjs")
    $script:results += [pscustomobject]@{ Name = "contract-answer-trace"; Exit = $LASTEXITCODE }
    Write-Host "`n=== 4aj. contract-graph.mjs（native GraphRAG：建图 + 1-hop 查询扩展 trace）===" -ForegroundColor Cyan
    $env:NEXRAG_BASE = $Base
    node (Join-Path $PSScriptRoot "contract-graph.mjs")
    $script:results += [pscustomobject]@{ Name = "contract-graph"; Exit = $LASTEXITCODE }
    Write-Host "`n=== 4ak. contract-office.mjs（docx/xlsx/pptx 原生正文抽取 + native 检索）===" -ForegroundColor Cyan
    $env:NEXRAG_BASE = $Base
    node (Join-Path $PSScriptRoot "contract-office.mjs")
    $script:results += [pscustomobject]@{ Name = "contract-office"; Exit = $LASTEXITCODE }
    if ($env:NEXRAG_SMTP_HOST) {
      Write-Host "`n=== 4af. contract-smtp.ps1（真实 SMTP 邮件推送）===" -ForegroundColor Cyan
      & pwsh -File (Join-Path $PSScriptRoot "contract-smtp.ps1") -BaseUrl $Base
      $script:results += [pscustomobject]@{ Name = "contract-smtp"; Exit = $LASTEXITCODE }
    }
    Write-Host "`n=== 4ag. contract-pdf-layout.mjs（数字版 PDF 版面还原 + 表格提取）===" -ForegroundColor Cyan
    node (Join-Path $PSScriptRoot "contract-pdf-layout.mjs")
    $script:results += [pscustomobject]@{ Name = "contract-pdf-layout"; Exit = $LASTEXITCODE }
    Write-Host "`n=== 4ai. contract-pdf-external.ps1（外部 JBIG2/JPX 解码 + 外部 OCR 框版面）===" -ForegroundColor Cyan
    & pwsh -File (Join-Path $PSScriptRoot "contract-pdf-external.ps1") -ServerExe $ServerExe -ServerPort 18085 -MockUrl $Mock
    $script:results += [pscustomobject]@{ Name = "contract-pdf-external"; Exit = $LASTEXITCODE }
    Write-Host "`n=== 4ae. contract-js-sdk.mjs（JS SDK：chat/embeddings/rerank/流式）===" -ForegroundColor Cyan
    $env:NEXRAG_BASE = $Base
    node (Join-Path $PSScriptRoot "contract-js-sdk.mjs")
    $script:results += [pscustomobject]@{ Name = "contract-js-sdk"; Exit = $LASTEXITCODE }
    if ((Get-Command python -ErrorAction SilentlyContinue) -and (Get-Command go -ErrorAction SilentlyContinue)) {
      Write-Host "`n=== 4al. contract-sdk-pygo.mjs（Python + Go SDK 真实后端 E2E）===" -ForegroundColor Cyan
      $env:NEXRAG_BASE = $Base
      $env:NEXRAG_MOCK_URL = $Mock
      node (Join-Path $PSScriptRoot "contract-sdk-pygo.mjs")
      $script:results += [pscustomobject]@{ Name = "contract-sdk-pygo"; Exit = $LASTEXITCODE }
    } else {
      Write-Host "  [skip] 未同时找到 python 与 go，跳过 contract-sdk-pygo" -ForegroundColor Yellow
    }
    Write-Host "`n=== 4am. contract-model-vendors.mjs（多厂商模型适配器：Anthropic / Gemini 走真实 HTTP）===" -ForegroundColor Cyan
    $env:NEXRAG_BASE = $Base
    $env:NEXRAG_MOCK_URL = $Mock
    node (Join-Path $PSScriptRoot "contract-model-vendors.mjs")
    $script:results += [pscustomobject]@{ Name = "contract-model-vendors"; Exit = $LASTEXITCODE }
    Write-Host "`n=== 4an. contract-channel-im.mjs（Telegram / Slack 渠道：验签 + 问答 + 异步出站）===" -ForegroundColor Cyan
    $env:NEXRAG_BASE = $Base
    $env:NEXRAG_MOCK_URL = $Mock
    node (Join-Path $PSScriptRoot "contract-channel-im.mjs")
    $script:results += [pscustomobject]@{ Name = "contract-channel-im"; Exit = $LASTEXITCODE }
    Write-Host "`n=== 4ao. contract-workbench.mjs（人工坐席工作台：转工单 + 坐席回复 + 认领）===" -ForegroundColor Cyan
    $env:NEXRAG_BASE = $Base
    node (Join-Path $PSScriptRoot "contract-workbench.mjs")
    $script:results += [pscustomobject]@{ Name = "contract-workbench"; Exit = $LASTEXITCODE }
    Write-Host "`n=== 4ap. contract-whitelabel.mjs（应用级白标：品牌色 / logo / 隐藏署名）===" -ForegroundColor Cyan
    $env:NEXRAG_BASE = $Base
    node (Join-Path $PSScriptRoot "contract-whitelabel.mjs")
    $script:results += [pscustomobject]@{ Name = "contract-whitelabel"; Exit = $LASTEXITCODE }
    Write-Host "`n=== 4aq. contract-webhook-sign.mjs（Webhook HMAC 签名：验真 + 伪造被拒）===" -ForegroundColor Cyan
    $env:NEXRAG_BASE = $Base
    node (Join-Path $PSScriptRoot "contract-webhook-sign.mjs")
    $script:results += [pscustomobject]@{ Name = "contract-webhook-sign"; Exit = $LASTEXITCODE }
    Write-Host "`n=== 4ar. contract-mention.ps1（备注 @ 提及 -> 框架站内消息中心：投递/去重/越权/级联清理）===" -ForegroundColor Cyan
    & pwsh -File (Join-Path $PSScriptRoot "contract-mention.ps1") -BaseUrl $Base
    $script:results += [pscustomobject]@{ Name = "contract-mention"; Exit = $LASTEXITCODE }
    Write-Host "`n=== 4as. contract-ticket-loop.mjs（渠道转人工闭环：建单 → 坐席回复原路发回渠道）===" -ForegroundColor Cyan
    $env:NEXRAG_BASE = $Base
    $env:NEXRAG_MOCK_URL = $Mock
    node (Join-Path $PSScriptRoot "contract-ticket-loop.mjs")
    $script:results += [pscustomobject]@{ Name = "contract-ticket-loop"; Exit = $LASTEXITCODE }
    Write-Host "`n=== 4at. contract-sla.mjs（工单首响 SLA：超时催办一次 + 首响后停催 + 默认 SLA）===" -ForegroundColor Cyan
    $env:NEXRAG_BASE = $Base
    $env:NEXRAG_MOCK_URL = $Mock
    node (Join-Path $PSScriptRoot "contract-sla.mjs")
    $script:results += [pscustomobject]@{ Name = "contract-sla"; Exit = $LASTEXITCODE }
    Write-Host "`n=== 4au. contract-note-visibility.ps1（备注可见性 + @ 补全候选：私密仅作者可见/他人不可删）===" -ForegroundColor Cyan
    & pwsh -File (Join-Path $PSScriptRoot "contract-note-visibility.ps1") -BaseUrl $Base
    $script:results += [pscustomobject]@{ Name = "contract-note-visibility"; Exit = $LASTEXITCODE }
    Write-Host "`n=== 4av. contract-channel-media.mjs（渠道媒体：Telegram/Slack 落盘可下载 + 企微只记元数据）===" -ForegroundColor Cyan
    $env:NEXRAG_BASE = $Base
    $env:NEXRAG_MOCK_URL = $Mock
    node (Join-Path $PSScriptRoot "contract-channel-media.mjs")
    $script:results += [pscustomobject]@{ Name = "contract-channel-media"; Exit = $LASTEXITCODE }
    if ($env:NEXRAG_OBJSTORE_KIND -eq "s3") {
      Write-Host "`n=== 4ab. contract-objstore-s3-backup.mjs（S3 备份落盘 + ListObjectsV2 + 恢复预检）===" -ForegroundColor Cyan
      node (Join-Path $PSScriptRoot "contract-objstore-s3-backup.mjs")
      $script:results += [pscustomobject]@{ Name = "contract-objstore-s3-backup"; Exit = $LASTEXITCODE }
    }
  } else {
    Write-Host "  [skip] 未找到 node，跳过 contract-doctext / contract-multi-image" -ForegroundColor Yellow
  }
  Write-Host "`n=== 5. check-pages.ps1（静态审计）===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "check-pages.ps1")
  $script:results += [pscustomobject]@{ Name = "check-pages"; Exit = $LASTEXITCODE }

  if ($WithPages) {
    Write-Host "`n=== 6. verify-pages.ps1（前端逐页联调：真实后端 + 真实 MySQL + Chrome）===" -ForegroundColor Cyan
    $pwDir = if ($env:RAGV_PW_DIR) { $env:RAGV_PW_DIR } else { Join-Path $env:TEMP "ragpw" }
    if (-not (Test-Path (Join-Path $pwDir "node_modules\playwright-core"))) {
      Write-Host ("  [skip] 未找到 playwright-core 于 " + $pwDir + "（先 npm i playwright-core），跳过 verify-pages") -ForegroundColor Yellow
    } else {
      & pwsh -File (Join-Path $PSScriptRoot "verify-pages.ps1") -ServerPort $ServerPort -SkipServerStart -Chat -Ui
      $script:results += [pscustomobject]@{ Name = "verify-pages"; Exit = $LASTEXITCODE }
    }
  }

  Write-Host "`n=== 7. license-audit.ps1（许可合规体检：全链路宽松许可，零商业授权）===" -ForegroundColor Cyan
  & pwsh -File (Join-Path $PSScriptRoot "license-audit.ps1") -Out (Join-Path $root "data\sbom")
  $script:results += [pscustomobject]@{ Name = "license-audit"; Exit = $LASTEXITCODE }
}
finally {
  Stop-Named "nexadmin-server"; Stop-Named "mockmodel"
  Write-Host "`n  [cleanup] 已停止 nexadmin-server / mockmodel"
}

Write-Host "`n================ 汇总 ================" -ForegroundColor Cyan
$script:results | ForEach-Object {
  $tag = if ($_.Exit -eq 0) { "[PASS]" } else { "[FAIL]" }
  $color = if ($_.Exit -eq 0) { "Green" } else { "Red" }
  Write-Host ("  " + $tag + " " + $_.Name + " (exit=" + $_.Exit + ")") -ForegroundColor $color
}
$failed = @($script:results | Where-Object { $_.Exit -ne 0 }).Count
Write-Host ("== smoke-all: " + $script:results.Count + " 组，失败 " + $failed + " ==")
if ($failed -gt 0) { exit 1 }
