# contract-batch.ps1 —— ragops「批量问答」+「知识缺口」端到端契约自证（真实后端 + 真实 MySQL）。
# 覆盖链路：
#   ① 建知识库 POST /ragkbs，并灌入 1 篇文档 POST /ragdocs（本机 native 本地引擎，零外部依赖）；
#   ② POST /ragops/batch-jobs 建批量问答任务（问题列表）-> POST /ragops/batch-jobs/:id/run
#      -> 轮询 GET /ragops/batch-jobs/:id 直到终态（带超时上限）-> 断言条目数与「有产出」；
#   ②.5 POST /ragops/batch-jobs 支持 fileName + content(base64) 导入 xlsx/csv/txt 问题清单（含空/非法/仅表头负例）；
#   ③ GET /ragops/batch-jobs/:id/export 返回 200 且 Content-Type 像 xlsx；
#   ④ POST /ragops/gaps/analyze 缺口分析 + GET /ragops/gaps 分页读取 + PUT/DELETE 缺口关闭 / 删除；
#   ④ POST /ragops/gaps/analyze 缺口分析 + GET /ragops/gaps 分页读取；
#   ⑤ 清理 batch job 与 KB/文档，复查无残留。
# 说明：批量问答走 native 本地引擎（ragengine 默认 kind=native），不调用 LLM；-MockUrl 仅作前置存活探测（未起则 SKIP）。
# 前置：① nexadmin-server 在 -BaseUrl（本机 18080 起）；② 本机 MySQL 已在 config/config.yaml 配好。
# 用法：$env:NEXADMIN_SERVER_PORT='18080'; <起服务>; pwsh -File internal/deploy/rag/tools/contract-batch.ps1
param(
  [string]$BaseUrl = "http://127.0.0.1:18080",
  [string]$MockUrl = "http://127.0.0.1:19090",
  [string]$User    = "admin",
  [string]$Pass    = "Admin@12345"
)
$ErrorActionPreference = "Stop"
$Api  = $BaseUrl.TrimEnd("/") + "/api/v1"
$Mock = $MockUrl.TrimEnd("/")
$script:okN = 0; $script:badN = 0
function Ok($m){ $script:okN++; Write-Host ("  [PASS] " + $m) -ForegroundColor Green }
function Bad($m, $e){ $script:badN++; Write-Host ("  [FAIL] " + $m + " :: " + $e) -ForegroundColor Red }
function Note($m){ Write-Host ("  [note] " + $m) -ForegroundColor DarkGray }

# 3 条问题：覆盖不同意图，便于观察产出（批量问答不传知识库，跑 native 引擎的「无依据」兜底路径）。
$questions = @(
  "报销制度的流程是怎样的？",
  "年假如何申请？",
  "公司有哪些信息安全规范？"
)
$stamp = Get-Date -Format "MMddHHmmss"
$kbId = $null; $docId = $null; $jobId = $null; $importJobId = $null; $gapId = $null; $colJobId = $null; $appId = $null; $appJobId = $null

function Get-Json($u){ Invoke-RestMethod -Uri ("$Api$u") -Method Get -Headers $H }
function Post-Json($u, $obj){
  $b = if ($null -eq $obj) { "{}" } else { $obj | ConvertTo-Json -Depth 8 -Compress }
  Invoke-RestMethod -Uri ("$Api$u") -Method Post -Headers $H -Body $b -ContentType "application/json"
}
function Get-Raw($u){ Invoke-WebRequest -Uri ("$Api$u") -Method Get -Headers $H -SkipHttpErrorCheck -TimeoutSec 60 }
function Del-Json($u){ Invoke-WebRequest -Uri ("$Api$u") -Method Delete -Headers $H -SkipHttpErrorCheck -TimeoutSec 60 }
function Put-Json($u, $obj){
  $b = if ($null -eq $obj) { "{}" } else { $obj | ConvertTo-Json -Depth 8 -Compress }
  Invoke-RestMethod -Uri ("$Api$u") -Method Put -Headers $H -Body $b -ContentType "application/json"
}
function Post-Raw($u, $obj){
  $b = if ($null -eq $obj) { "{}" } else { $obj | ConvertTo-Json -Depth 8 -Compress }
  Invoke-WebRequest -Uri ("$Api$u") -Method Post -Headers $H -Body $b -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 60
}

try {
  # ---- 登录 ----
  $loginBody = @{ type="password"; username=$User; password=$Pass } | ConvertTo-Json -Compress
  $login = Invoke-RestMethod -Uri "$Api/auth/login" -Method Post -Body $loginBody -ContentType "application/json"
  if ($login.code -ne 0 -or -not $login.data.accessToken) { throw ("登录失败: " + ($login | ConvertTo-Json -Compress)) }
  $H = @{ Authorization = "Bearer " + $login.data.accessToken }
  Ok "login"

  # ---- 前置：mockmodel 存活探测（可选；本链路不依赖，未起则 SKIP 不判负）----
  try {
    $mh = Invoke-WebRequest -Uri "$Mock/health" -Method Get -SkipHttpErrorCheck -TimeoutSec 10
    if ($mh.StatusCode -eq 200) { Ok "mockmodel health" }
    else { Write-Host ("  [SKIP] mockmodel health (status=" + $mh.StatusCode + ")") -ForegroundColor Yellow }
  } catch {
    Write-Host ("  [SKIP] mockmodel health (未运行: " + $_.Exception.Message + ")") -ForegroundColor Yellow
  }

  Write-Host "[1] 建知识库 + 灌入文档" -ForegroundColor Cyan
  # ---- ① 建知识库 ----
  $kb = Post-Json "/ragkbs" @{ name=("contract-batch-kb-" + $stamp); description="contract-batch 契约自证" }
  if ($kb.code -ne 0) { throw ("建知识库 code=" + $kb.code + " msg=" + $kb.message) }
  $kbId = $kb.data.id
  Ok ("建知识库 (id=" + $kbId + ", status=" + $kb.data.status + ")")
  if ($kb.data.engineDatasetId) { Ok ("知识库就绪 (dataset=" + $kb.data.engineDatasetId + ")") }
  else { Note "知识库未拿到 engine dataset（引擎未启用时文档会停在 pending）" }

  # ---- ① 灌入 1 篇文档（/ragdocs 上传，content 为 base64）----
  $lines = @(
    "本文件供 contract-batch 契约自证使用。",
    "报销制度：差旅费用需在出差结束后 15 个工作日内于 OA 系统提交，附发票与审批单。",
    "年假申请：需提前 3 个工作日在 OA 提交，由直属主管审批通过后生效。"
  )
  $text = ($lines -join ([char]10))
  $b64 = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($text))
  $doc = Post-Json "/ragdocs" @{ kbId=$kbId; title=("contract-batch-doc-" + $stamp); filename="contract-batch.txt"; contentType="text/plain"; content=$b64 }
  if ($doc.code -ne 0) { throw ("上传文档 code=" + $doc.code + " msg=" + $doc.message) }
  $docId = $doc.data.id
  Ok ("上传文档 (id=" + $docId + ", status=" + $doc.data.status + ")")

  # 文档列表可见
  $docs = Get-Json ("/ragdocs?kbId=" + $kbId + "&pageSize=50")
  $found = @($docs.data.list | Where-Object { [string]$_.id -eq [string]$docId })
  if ($found.Count -ge 1) { Ok "文档已入库（列表可见）" } else { Bad "文档已入库" "列表未找到 docId" }

  # 切分（引擎/解析就绪时才应有分块；未就绪只提示不判负）
  try {
    $ck = Get-Json ("/ragdocs/" + $docId + "/chunks")
    $ckCount = @($ck.data).Count
    if ($ck.code -eq 0 -and $ckCount -ge 1) { Ok ("文档已切分 (chunks=" + $ckCount + ")") }
    else { Note ("文档暂未切分（chunks=" + $ckCount + "，解析未就绪时属正常）") }
  } catch { Note ("读取 chunks 失败: " + $_.Exception.Message) }

  # ---- ② 建批量问答任务 ----
  Write-Host "[2] 批量问答：建任务 -> 运行 -> 轮询 -> 断言" -ForegroundColor Cyan
  $job = Post-Json "/ragops/batch-jobs" @{ name=("contract-batch-job-" + $stamp); questions=$questions; kbIds=@($kbId) }
  if ($job.code -ne 0) { throw ("建批量任务 code=" + $job.code + " msg=" + $job.message) }
  $jobId = $job.data.id
  if ([int]$job.data.total -eq $questions.Count -and $job.data.status -eq "pending") {
    Ok ("建批量任务 (id=" + $jobId + ", total=" + $job.data.total + ", status=" + $job.data.status + ")")
  } else {
    Bad "建批量任务" ("total=" + $job.data.total + " status=" + $job.data.status + " want total=" + $questions.Count + "/status=pending")
  }

  # ---- ② 运行 ----
  $run = Post-Json ("/ragops/batch-jobs/" + $jobId + "/run") $null
  if ($run.code -eq 0) { Ok ("触发批量运行 (status=" + $run.data.status + ", done=" + $run.data.done + "/" + $run.data.total + ")") }
  else { Bad "触发批量运行" ("code=" + $run.code + " msg=" + $run.message) }

  # ---- ② 轮询到终态（超时上限 60s）----
  $terminal = @("success", "failed")
  $deadline = (Get-Date).AddSeconds(60)
  $jobStatus = ""
  $detail = $null
  while ((Get-Date) -lt $deadline) {
    $detail = Get-Json ("/ragops/batch-jobs/" + $jobId)
    if ($detail.code -ne 0) { break }
    $jobStatus = [string]$detail.data.job.status
    if ($terminal -contains $jobStatus) { break }
    Start-Sleep -Milliseconds 800
  }
  if ($terminal -contains $jobStatus) { Ok ("轮询到终态 (status=" + $jobStatus + ")") }
  else { Bad "轮询到终态" ("超时 60s，最后 status=" + $jobStatus) }
  if ($jobStatus -eq "failed") { Bad "批量运行成功" ("job.error=" + $detail.data.job.error) }

  # ---- ② 断言条目数 + 有产出 ----
  $items = @($detail.data.items)
  if ($items.Count -eq $questions.Count) { Ok ("条目数一致 (items=" + $items.Count + ")") }
  else { Bad "条目数一致" ("items=" + $items.Count + " want=" + $questions.Count) }

  $withAnswer = @($items | Where-Object { -not [string]::IsNullOrWhiteSpace([string]$_.answer) })
  if ($items.Count -ge 1 -and $withAnswer.Count -ge 1) {
    Ok ("结果有产出 (有回答 " + $withAnswer.Count + "/" + $items.Count + " 条)")
    $sample = [string]$withAnswer[0].answer
    $cut = [Math]::Min(48, $sample.Length)
    Note ("样例回答: " + $sample.Substring(0, $cut))
  } else {
    Bad "结果有产出" ("结果表有回答的条目=" + $withAnswer.Count + "（应 >= 1）")
  }

  # ---- ② 断言：目标知识库已生效（kbIds 回显 + 有检索命中）----
  $echo = @($job.data.kbIds)
  if ($echo -contains [string]$kbId) { Ok ("任务带回 kbIds (" + ($echo -join ",") + ")") }
  else { Bad "任务带回 kbIds" ("kbIds=" + ($echo -join ",") + " want 含 " + $kbId) }
  $cited = @($items | Where-Object { [double]$_.score -gt 0 })
  if ($cited.Count -ge 1) {
    Ok ("带知识库检索命中 (" + $cited.Count + "/" + $items.Count + " 条 score>0, 首条 score=" + $cited[0].score + ")")
  } else {
    Bad "带知识库检索命中" "无条目 score>0（kbIds 未生效？批量问答应检索指定知识库）"
  }

  # ---- ②.7 绑定应用（appId）：建应用 -> 用 appId 建批量任务 -> 运行 -> 断言按应用问答命中 ----
  Write-Host "[2.7] 批量问答：绑定应用（appId）" -ForegroundColor Cyan
  $app = Post-Json "/ragapps" @{ name=("contract-batch-app-" + $stamp); mode="simple"; kbIds=@($kbId); systemPrompt="依据知识库作答并给出引用。"; topk=5; enabled=$true }
  if ($app.code -eq 0 -and $app.data.id) { $appId = $app.data.id; Ok ("建应用 (id=" + $appId + ", kbIds=" + (@($app.data.kbIds) -join ",") + ")") }
  else { Bad "建应用" ("code=" + $app.code + " msg=" + $app.message) }
  if ($appId) {
    $ajob = Post-Json "/ragops/batch-jobs" @{ name=("contract-batch-appjob-" + $stamp); questions=@("报销流程是什么？"); appId=$appId }
    if ($ajob.code -eq 0 -and [string]$ajob.data.appId -eq [string]$appId) { $appJobId = $ajob.data.id; Ok ("按应用建批量任务 (id=" + $appJobId + ", appId=" + $ajob.data.appId + ")") }
    else { Bad "按应用建批量任务" ("code=" + $ajob.code + " appId=" + $ajob.data.appId + " want " + $appId) }
    if ($appJobId) {
      $arun = Post-Json ("/ragops/batch-jobs/" + $appJobId + "/run") $null
      if ($arun.code -eq 0) { Ok ("应用批量运行 (status=" + $arun.data.status + ", done=" + $arun.data.done + "/" + $arun.data.total + ")") } else { Bad "应用批量运行" ("code=" + $arun.code + " msg=" + $arun.message) }
      $adetail = Get-Json ("/ragops/batch-jobs/" + $appJobId)
      if ([string]$adetail.data.job.appId -eq [string]$appId) { Ok "任务详情回显 appId" } else { Bad "任务详情回显 appId" ("appId=" + $adetail.data.job.appId) }
      $aitems = @($adetail.data.items)
      $aCited = @($aitems | Where-Object { [double]$_.score -gt 0 })
      if ($aCited.Count -ge 1) { Ok ("按应用检索命中 (" + $aCited.Count + "/" + $aitems.Count + " 条 score>0)") } else { Bad "按应用检索命中" "无条目 score>0（appId 未生效？批量问答应按应用的知识库检索）" }
    }
  }
  # ---- ②.5 导入问题清单（xlsx/csv/txt -> base64 -> 建任务并断言条数）----
  Write-Host "[2.5] 批量问答：从文件导入问题清单" -ForegroundColor Cyan
  $importText = "问题" + [char]10 + "导入问题一" + [char]10 + "导入问题二" + [char]10
  $importB64 = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($importText))
  $imp = Post-Json "/ragops/batch-jobs" @{ name=("contract-batch-import-" + $stamp); questions=@(); kbIds=@($kbId); fileName="qs.csv"; content=$importB64 }
  if ($imp.code -eq 0 -and [int]$imp.data.total -eq 2) {
    Ok ("导入问题清单 (total=" + $imp.data.total + "，表头已剔除，base64=csv)")
    $importJobId = $imp.data.id
  } else {
    Bad "导入问题清单" ("code=" + $imp.code + " total=" + $imp.data.total + " msg=" + $imp.message + " want total=2")
  }
  if ($importJobId) {
    $run2 = Post-Json ("/ragops/batch-jobs/" + $importJobId + "/run") $null
    if ($run2.code -eq 0) { Ok ("导入任务运行 (done=" + $run2.data.done + "/" + $run2.data.total + ")") } else { Bad "导入任务运行" ("code=" + $run2.code + " msg=" + $run2.message) }
    $dl2 = Get-Json ("/ragops/batch-jobs/" + $importJobId)
    $items2 = @($dl2.data.items).Count
    if ($dl2.code -eq 0 -and $items2 -eq 2) { Ok ("导入任务条目数一致 (items=" + $items2 + ")") } else { Bad "导入任务条目数一致" ("items=" + $items2) }
  }
  # 问题在第二列（带表头）：自动按表头识别 question/q 列。
  $colText = "备注,问题" + [char]10 + "a,导入问题甲" + [char]10 + "b,导入问题乙" + [char]10
  $colB64 = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($colText))
  $impCol = Post-Json "/ragops/batch-jobs" @{ name=("contract-batch-col-" + $stamp); questions=@(); kbIds=@($kbId); fileName="two-col.csv"; content=$colB64 }
  if ($impCol.code -eq 0 -and [int]$impCol.data.total -eq 2) { $colJobId = $impCol.data.id; Ok ("按表头识别问题列 (total=" + $impCol.data.total + ")") }
  else { Bad "按表头识别问题列" ("code=" + $impCol.code + " total=" + $impCol.data.total + " want 2") }
  # 指定不存在的问题列 -> 400
  $impColBad = Post-Raw "/ragops/batch-jobs" @{ name=("contract-batch-colbad-" + $stamp); questions=@(); fileName="two-col.csv"; content=$colB64; column="不存在列" }
  if ([int]$impColBad.StatusCode -eq 400) { Ok "指定不存在列拒绝 (400)" } else { Bad "指定不存在列" ("status=" + $impColBad.StatusCode + " want 400") }
  # 负例：既无问题也无文件 -> 应拒
  $neg1 = Post-Raw "/ragops/batch-jobs" @{ name=("contract-batch-neg-" + $stamp); questions=@() }
  if ([int]$neg1.StatusCode -eq 400) { Ok "拒绝空问题清单 (400)" } else { Bad "拒绝空问题清单" ("status=" + $neg1.StatusCode + " want 400") }
  # 负例：非法 base64 -> 应拒
  $neg2 = Post-Raw "/ragops/batch-jobs" @{ name=("contract-batch-neg-" + $stamp); questions=@(); fileName="qs.csv"; content="!!!not-base64!!!" }
  if ([int]$neg2.StatusCode -eq 400) { Ok "拒绝非法 base64 (400)" } else { Bad "拒绝非法 base64" ("status=" + $neg2.StatusCode + " want 400") }
  # 负例：只有表头 -> 应拒（回归「表头剔除」修复）
  $hdrB64 = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes("问题" + [char]10))
  $neg3 = Post-Raw "/ragops/batch-jobs" @{ name=("contract-batch-neg-" + $stamp); questions=@(); fileName="qs.csv"; content=$hdrB64 }
  if ([int]$neg3.StatusCode -eq 400) { Ok "拒绝仅表头文件 (400)" } else { Bad "拒绝仅表头文件" ("status=" + $neg3.StatusCode + " want 400") }
  # ---- ③ 导出 xlsx ----
  Write-Host "[3] 导出 xlsx" -ForegroundColor Cyan
  $exp = Get-Raw ("/ragops/batch-jobs/" + $jobId + "/export")
  $ctype = [string]$exp.Headers."Content-Type"
  $bytes = [int64]$exp.RawContentLength
  if ($exp.StatusCode -eq 200 -and $ctype -like "*spreadsheet*" -and $bytes -gt 0) {
    Ok ("导出 200 且为 xlsx (" + $ctype + ", " + $bytes + " bytes)")
  } else {
    Bad "导出 xlsx" ("status=" + $exp.StatusCode + " type=" + $ctype + " bytes=" + $bytes)
  }

  # ---- ④ 知识缺口：分析 + 分页 ----
  Write-Host "[4] 知识缺口：分析 + 分页" -ForegroundColor Cyan
  $an = Post-Json "/ragops/gaps/analyze" $null
  if ($an.code -eq 0) {
    if ($null -ne $an.data.scanned -and $null -ne $an.data.created) {
      Ok ("缺口分析 (scanned=" + $an.data.scanned + ", created=" + $an.data.created + ")")
    } else {
      Bad "缺口分析结构" ("data=" + ($an.data | ConvertTo-Json -Compress))
    }
    if ($an.data.note) {
      Bad "缺口分析不应报错" ("note=" + $an.data.note)
    } else {
      Ok "缺口分析未报错（biz_rag_message 的 question/top_score 列可用，回归迁移 026）"
    }
  } else {
    Bad "缺口分析" ("code=" + $an.code + " msg=" + $an.message)
  }

  $gaps = Get-Json "/ragops/gaps?page=1&pageSize=5"
  if ($gaps.code -eq 0 -and $null -ne $gaps.data.list -and $null -ne $gaps.data.total) {
    Ok ("缺口分页可读 (total=" + $gaps.data.total + ", page=" + $gaps.data.page + ", pageSize=" + $gaps.data.pageSize + ")")
  } else {
    Bad "缺口分页可读" ("code=" + $gaps.code + " data=" + ($gaps.data | ConvertTo-Json -Compress))
  }

  # ---- ④.5 缺口状态流转：关闭 / 忽略 / 重开 + 删除（回归 §33）----
  Write-Host "[4.5] 知识缺口：关闭 / 忽略 / 重开 / 删除" -ForegroundColor Cyan
  $g = Post-Json "/ragops/gaps" @{ question=("contract-batch-gap-" + $stamp); cluster="contract"; status="open" }
  if ($g.code -eq 0 -and $g.data.status -eq "open") { $gapId = $g.data.id; Ok ("登记缺口 (id=" + $gapId + ", status=open)") }
  else { Bad "登记缺口" ("code=" + $g.code + " msg=" + $g.message) }
  if ($gapId) {
    $before = Get-Json "/ragops/gaps?page=1&pageSize=1"
    $totalBefore = [int]$before.data.total
    $rv = Put-Json ("/ragops/gaps/" + $gapId) @{ status="resolved" }
    if ($rv.code -eq 0 -and $rv.data.status -eq "resolved") { Ok "缺口关闭 (resolved)" } else { Bad "缺口关闭" ("code=" + $rv.code + " status=" + $rv.data.status + " msg=" + $rv.message) }
    $ig = Put-Json ("/ragops/gaps/" + $gapId) @{ status="ignored" }
    if ($ig.code -eq 0 -and $ig.data.status -eq "ignored") { Ok "缺口忽略 (ignored)" } else { Bad "缺口忽略" ("code=" + $ig.code + " status=" + $ig.data.status) }
    $ro = Put-Json ("/ragops/gaps/" + $gapId) @{ status="open" }
    if ($ro.code -eq 0 -and $ro.data.status -eq "open") { Ok "缺口重新打开 (open)" } else { Bad "缺口重新打开" ("code=" + $ro.code + " status=" + $ro.data.status) }
    $badSt = Invoke-WebRequest -Uri ("$Api/ragops/gaps/" + $gapId) -Method Put -Headers $H -Body '{"status":"nope"}' -ContentType "application/json" -SkipHttpErrorCheck -TimeoutSec 60
    if ([int]$badSt.StatusCode -eq 400) { Ok "拒绝非法状态 (400)" } else { Bad "拒绝非法状态" ("status=" + $badSt.StatusCode + " want 400") }
    $del = Del-Json ("/ragops/gaps?ids=" + $gapId)
    if ([int]$del.StatusCode -eq 200) { Ok "缺口删除 (200)" } else { Bad "缺口删除" ("status=" + $del.StatusCode) }
    $after = Get-Json "/ragops/gaps?page=1&pageSize=1"
    if ([int]$after.data.total -eq ($totalBefore - 1)) { Ok ("缺口数已回落 (" + $totalBefore + " -> " + $after.data.total + ")") } else { Bad "缺口数回落" ("before=" + $totalBefore + " after=" + $after.data.total) }
    $gapId = $null
  }
  # ---- 鉴权：匿名应被拒 ----
  try {
    Invoke-RestMethod -Uri "$Api/ragops/batch-jobs" -Method Get | Out-Null
    Bad "no token rejected" "未拒绝匿名请求"
  } catch { Ok "no token rejected (401)" }
}
catch {
  Bad "fatal" $_.Exception.Message
}
finally {
  # ---- ⑤ 清理：删 batch job、文档、知识库，并复查无残留 ----
  Write-Host "[5] 清理与复查" -ForegroundColor Cyan
  try {
    if ($jobId) { Del-Json ("/ragops/batch-jobs/" + $jobId) | Out-Null }
    if ($importJobId) { Del-Json ("/ragops/batch-jobs/" + $importJobId) | Out-Null }
    if ($colJobId) { Del-Json ("/ragops/batch-jobs/" + $colJobId) | Out-Null }
    if ($appJobId) { Del-Json ("/ragops/batch-jobs/" + $appJobId) | Out-Null }
    if ($gapId) { Del-Json ("/ragops/gaps?ids=" + $gapId) | Out-Null }
    if ($docId) { Del-Json ("/ragdocs?ids=" + $docId) | Out-Null }
    if ($kbId)  { Del-Json ("/ragkbs/" + $kbId) | Out-Null }
    if ($appId) { Del-Json ("/ragapps/" + $appId) | Out-Null }

    $left = 0
    if ($jobId) { if ((Get-Raw ("/ragops/batch-jobs/" + $jobId)).StatusCode -ne 404) { $left++ } }
    if ($importJobId) { if ((Get-Raw ("/ragops/batch-jobs/" + $importJobId)).StatusCode -ne 404) { $left++ } }
    if ($colJobId) { if ((Get-Raw ("/ragops/batch-jobs/" + $colJobId)).StatusCode -ne 404) { $left++ } }
    if ($appJobId) { if ((Get-Raw ("/ragops/batch-jobs/" + $appJobId)).StatusCode -ne 404) { $left++ } }
    if ($appId) { if ((Get-Raw ("/ragapps/" + $appId)).StatusCode -ne 404) { $left++ } }
    if ($gapId) { $left++ }   # 缺口已在本步删除；若残留则计入
    if ($kbId)  { if ((Get-Raw ("/ragkbs/" + $kbId)).StatusCode -ne 404) { $left++ } }
    if ($kbId)  {
      $dl = Get-Json ("/ragdocs?kbId=" + $kbId + "&pageSize=50")
      if ($null -ne $dl.data.total -and [int]$dl.data.total -ne 0) { $left++ }
    }
    if ($left -eq 0) { Ok "cleanup (0 leftover)" } else { Bad "cleanup" ("仍有 " + $left + " 项残留") }
  } catch { Bad "cleanup" $_.Exception.Message }
}

Write-Host ("`n== contract-batch: PASS=" + $script:okN + " FAIL=" + $script:badN + " ==")
if ($script:badN -gt 0) { exit 1 }