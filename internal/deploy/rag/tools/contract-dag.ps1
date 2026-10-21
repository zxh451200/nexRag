# contract-dag.ps1 —— 扩展 DAG 节点端到端验证（真实后端）：
#   assign / code / iteration / document-extractor / tool / subflow 六个新节点。
# 建一张主工作流（含全部新节点）+ 一张子流程 + 一个 HTTP 工具，运行并断言结果，跑完清理。
#
# 前置：① nexadmin-server 在 -BaseUrl；② mockmodel 在 -MockUrl（tool 节点指向 /health）。
# 用法：pwsh -File internal/deploy/rag/tools/contract-dag.ps1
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
  if ($null -ne $body) { $p.Body = ($body | ConvertTo-Json -Depth 16 -Compress); $p.ContentType = "application/json" }
  $r = Invoke-WebRequest @p
  $j = $null; try { $j = $r.Content | ConvertFrom-Json } catch {}
  [pscustomobject]@{ Status = [int]$r.StatusCode; Raw = $r.Content; Json = $j }
}

$login = Req POST "$Api/auth/login" @{ type = "password"; username = $User; password = $Pass }
if ($login.Status -ne 200) { throw "登录失败: " + $login.Raw }
$H = @{ Authorization = "Bearer " + $login.Json.data.accessToken }
Ok "login"

$created = @{ workflows = @(); tools = @(); kbs = @(); docs = @() }
try {
  # --- 子流程：start -> end ---
  $subGraph = @{ nodes = @(
      @{ id = "start"; type = "start"; data = @{} },
      @{ id = "end"; type = "end"; data = @{ output = "子流程:{{question}}" } }
    ); edges = @( @{ id = "e1"; source = "start"; target = "end" } ) }
  $sub = Req POST "$Api/ragorches/workflows" @{ name = "cd-sub"; graph = $subGraph; enabled = $true } $H
  if ($sub.Status -ne 200) { throw "建子流程失败: " + $sub.Raw }
  $subId = $sub.Json.data.id; $created.workflows += $subId
  Ok ("建子流程 ($subId)")

  # --- HTTP 工具（指向 mockmodel）---
  $tool = Req POST "$Api/ragagents/tools" @{ name = "cd-http"; type = "http"; description = "dag smoke"; enabled = $true; config = @{ url = ($MockUrl.TrimEnd("/") + "/health"); method = "GET" } } $H
  if ($tool.Status -ne 200) { throw "建工具失败: " + $tool.Raw }
  $toolId = $tool.Json.data.id; $created.tools += $toolId
  Ok ("建 HTTP 工具 ($toolId)")

  # --- 主工作流：start -> assign -> code -> iteration -> document-extractor -> tool -> subflow -> end ---
  $mainGraph = @{ nodes = @(
      @{ id = "s";  type = "start"; data = @{} },
      @{ id = "a";  type = "assign"; data = @{ assignments = @{ who = "{{question}}" } } },
      @{ id = "c";  type = "code"; data = @{ code = "{{ upper .question }}" } },
      @{ id = "it"; type = "iteration"; data = @{ input = "{{input.list}}"; template = "#{{index}}:{{item}}" } },
      @{ id = "de"; type = "document-extractor"; data = @{ content = "<b>正文</b>"; format = "html" } },
      @{ id = "tl"; type = "tool"; data = @{ toolId = "$toolId"; arguments = "" } },
      @{ id = "sf"; type = "subflow"; data = @{ workflowId = "$subId" } },
      @{ id = "e";  type = "end"; data = @{ output = "Q={{question}}|C={{c.output}}|N={{it.count}}|D={{de.output}}|A={{a.who}}|T={{tl.result}}|S={{sf.answer}}" } }
    ); edges = @(
      @{ id = "1"; source = "s"; target = "a" },
      @{ id = "2"; source = "a"; target = "c" },
      @{ id = "3"; source = "c"; target = "it" },
      @{ id = "4"; source = "it"; target = "de" },
      @{ id = "5"; source = "de"; target = "tl" },
      @{ id = "6"; source = "tl"; target = "sf" },
      @{ id = "7"; source = "sf"; target = "e" }
    ) }
  $main = Req POST "$Api/ragorches/workflows" @{ name = "cd-main"; graph = $mainGraph; enabled = $true } $H
  if ($main.Status -ne 200) { throw "建主工作流失败: " + $main.Raw }
  $mainId = $main.Json.data.id; $created.workflows += $mainId
  Ok ("建主工作流 ($mainId)")

  $val = Req POST "$Api/ragorches/workflows/$mainId/validate" $null $H
  if ($val.Json.data.ok) { Ok ("校验通过：" + $val.Json.data.nodeCount + " 节点") } else { Bad "校验" ($val.Json.data.errors -join "; ") }

  $run = Req POST "$Api/ragorches/workflows/$mainId/run" @{ inputs = @{ question = "hello"; list = @("x", "y") } } $H
  if ($run.Status -ne 200) { throw "运行失败: " + $run.Raw }
  if ($run.Json.data.status -eq "success") { Ok "运行 status=success" } else { Bad "运行状态" ($run.Json.data.status + " " + $run.Json.data.error) }
  $ans = [string]$run.Json.data.outputs.answer
  Write-Host ("    answer = " + $ans) -ForegroundColor DarkGray
  foreach ($frag in @("C=HELLO", "N=2", "D=正文", "A=hello", "S=子流程:hello")) {
    if ($ans.Contains($frag)) { Ok ("答案包含 " + $frag) } else { Bad ("答案缺少 " + $frag) $ans }
  }
  if ($ans -match "T=\{") { Ok "tool 节点有返回（T={...}）" } else { Bad "tool 节点无返回" $ans }
  if ($ans -match "N=2|ITEMS") { } # 仅占位
  $tlNode = @($run.Json.data.nodes | Where-Object { $_.nodeId -eq "tl" })[0]
  if ($tlNode -and $tlNode.status -eq "success") { Ok "tool 节点 status=success" } else { Bad "tool 节点状态" ($tlNode.status + " " + $tlNode.error) }
  $sfNode = @($run.Json.data.nodes | Where-Object { $_.nodeId -eq "sf" })[0]
  if ($sfNode -and $sfNode.status -eq "success") { Ok "subflow 节点 status=success" } else { Bad "subflow 节点状态" ($sfNode.status + " " + $sfNode.error) }
  # ===== [出口③ ragorch] knowledge-retrieval 节点独立出口（交付文档 §5 覆盖缺口）=====
  # 三处检索出口（ragkb.Retrieve / ragpipeline.retrieveFused / ragorch 知识检索节点）共用 ragdoclive，
  # 这里独立断言 ragorch 这一出口：命中（含唯一令牌）、过期过滤、知识库不存在 -> 空命中且非 500。
  Write-Host "[4] 出口③ ragorch 知识检索节点" -ForegroundColor Cyan
  $tok3 = "nexdagtok" + (Get-Date -Format "MMddHHmmss")
  $kb3 = Req POST "$Api/ragkbs" @{ name = ("cd-kr-kb-" + $tok3); description = "exit3 ragorch" } $H
  if ($kb3.Status -ne 200 -or -not $kb3.Json.data.id) { throw ("建出口③ KB 失败: " + $kb3.Raw) }
  $kb3Id = [string]$kb3.Json.data.id; $created.kbs += $kb3Id
  $doc3Text = "nexRag 出口③ 契约文档。唯一令牌 " + $tok3 + " 用于验证工作流 knowledge-retrieval 节点的检索命中与过期过滤。"
  $doc3B64 = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($doc3Text))
  $doc3 = Req POST "$Api/ragdocs" @{ kbId = $kb3Id; title = ("cd-kr-doc-" + $tok3); filename = "kr.txt"; contentType = "text/plain"; content = $doc3B64 } $H
  if ($doc3.Status -ne 200 -or $doc3.Json.data.status -ne "done") { throw ("出口③ 上传失败: " + $doc3.Raw) }
  $doc3Id = [string]$doc3.Json.data.id; $created.docs += $doc3Id
  Ok ("出口③ KB/Doc 就绪 (kb=" + $kb3Id + " doc=" + $doc3Id + " chunk=" + $doc3.Json.data.chunkCount + ")")

  $krGraph = @{ nodes = @(
      @{ id = "s";  type = "start"; data = @{} },
      @{ id = "kr"; type = "knowledge-retrieval"; data = @{ kbIds = @($kb3Id); query = "{{question}}"; topK = 5 } },
      @{ id = "e";  type = "end"; data = @{ output = "{{kr.output}}" } }
    ); edges = @(
      @{ id = "1"; source = "s"; target = "kr" },
      @{ id = "2"; source = "kr"; target = "e" }
    ) }
  $krWf = Req POST "$Api/ragorches/workflows" @{ name = "cd-kr"; graph = $krGraph; enabled = $true } $H
  if ($krWf.Status -ne 200 -or -not $krWf.Json.data.id) { throw ("建出口③ 工作流失败: " + $krWf.Raw) }
  $krWfId = [string]$krWf.Json.data.id; $created.workflows += $krWfId

  $krRun = Req POST "$Api/ragorches/workflows/$krWfId/run" @{ inputs = @{ question = $tok3 } } $H
  if ($krRun.Status -ne 200) { throw ("出口③ 运行失败: " + $krRun.Raw) }
  if ($krRun.Json.data.status -eq "success") { Ok "[出口③ ragorch] 运行 status=success" } else { Bad "[出口③ ragorch] 运行状态" ($krRun.Json.data.status + " " + $krRun.Json.data.error) }
  $krNode = @($krRun.Json.data.nodes | Where-Object { $_.nodeId -eq "kr" })[0]
  if ($krNode -and $krNode.status -eq "success") { Ok "[出口③ ragorch] 检索节点 status=success" } else { Bad "[出口③ ragorch] 检索节点状态" ([string]$krNode.status + " " + [string]$krNode.error) }
  $krChunks = @($krNode.output.chunks | Where-Object { $null -ne $_ })
  if ($krChunks.Count -ge 1) { Ok ("[出口③ ragorch] 检索节点命中 " + $krChunks.Count + " 段") } else { Bad "[出口③ ragorch] 检索节点应命中" ($krNode.output | ConvertTo-Json -Compress) }
  $krTokHit = @($krChunks | Where-Object { $_.content -and $_.content.Contains($tok3) }).Count
  if ($krTokHit -ge 1) { Ok "[出口③ ragorch] 检索节点输出含唯一令牌" } else { Bad "[出口③ ragorch] 检索节点输出应含唯一令牌" ("tokenHits=" + $krTokHit) }
  $krAns = [string]$krRun.Json.data.outputs.answer
  if ($krAns -and $krAns.Contains($tok3)) { Ok "[出口③ ragorch] 终答案含唯一令牌（节点输出已贯通 end）" } else { Bad "[出口③ ragorch] 终答案应含唯一令牌" $krAns }

  $pe3 = Req PUT "$Api/ragdocs/$doc3Id" @{ kbId = $kb3Id; title = ("cd-kr-doc-" + $tok3); expireAt = "2000-01-01 00:00:00" } $H
  if ($pe3.Status -eq 200) { Ok "[出口③ ragorch] PUT expireAt=过去" } else { Bad "[出口③ ragorch] PUT expireAt" ($pe3.Status.ToString() + " " + $pe3.Raw) }
  $krRun2 = Req POST "$Api/ragorches/workflows/$krWfId/run" @{ inputs = @{ question = $tok3 } } $H
  $krNode2 = @($krRun2.Json.data.nodes | Where-Object { $_.nodeId -eq "kr" })[0]
  $krChunks2 = @($krNode2.output.chunks | Where-Object { $null -ne $_ })
  if ([int]$krRun2.Status -eq 200 -and $krRun2.Json.data.status -eq "success" -and $krChunks2.Count -eq 0) { Ok "[出口③ ragorch] 过期文档再检索 0 命中（ragdoclive 在 ragorch 出口生效）" }
  else { Bad "[出口③ ragorch] 过期后应 0 命中" ("status=" + $krRun2.Status + " run=" + $krRun2.Json.data.status + " hits=" + $krChunks2.Count) }

  $krEmptyGraph = @{ nodes = @(
      @{ id = "s";  type = "start"; data = @{} },
      @{ id = "kr"; type = "knowledge-retrieval"; data = @{ kbIds = @("999999999999999999"); query = "{{question}}"; topK = 5 } },
      @{ id = "e";  type = "end"; data = @{ output = "{{kr.output}}" } }
    ); edges = @(
      @{ id = "1"; source = "s"; target = "kr" },
      @{ id = "2"; source = "kr"; target = "e" }
    ) }
  $krE = Req POST "$Api/ragorches/workflows" @{ name = "cd-kr-empty"; graph = $krEmptyGraph; enabled = $true } $H
  if ($krE.Status -ne 200 -or -not $krE.Json.data.id) { throw ("建出口③ 空库工作流失败: " + $krE.Raw) }
  $krEWfId = [string]$krE.Json.data.id; $created.workflows += $krEWfId
  $krERun = Req POST "$Api/ragorches/workflows/$krEWfId/run" @{ inputs = @{ question = $tok3 } } $H
  $krENode = @($krERun.Json.data.nodes | Where-Object { $_.nodeId -eq "kr" })[0]
  $krEChunks = @($krENode.output.chunks | Where-Object { $null -ne $_ })
  if ([int]$krERun.Status -eq 200 -and $krERun.Json.data.status -eq "success" -and $krENode.status -eq "success" -and $krEChunks.Count -eq 0) { Ok "[出口③ ragorch] 知识库不存在 -> 空命中且节点成功（非 500）" }
  else { Bad "[出口③ ragorch] 空库口径" ("status=" + $krERun.Status + " run=" + $krERun.Json.data.status + " node=" + [string]$krENode.status + " hits=" + $krEChunks.Count) }
}
finally {
  foreach ($id in $created.workflows) { Req DELETE "$Api/ragorches/workflows/$id" $null $H | Out-Null }
  foreach ($id in $created.tools) { Req DELETE "$Api/ragagents/tools/$id" $null $H | Out-Null }
  foreach ($id in $created.docs) { Req DELETE "$Api/ragdocs/$id" $null $H | Out-Null }
  foreach ($id in $created.kbs)  { Req DELETE "$Api/ragkbs/$id"  $null $H | Out-Null }
  Write-Host ("  [cleanup] 删除工作流 " + $created.workflows.Count + " 个、工具 " + $created.tools.Count + " 个、文档 " + $created.docs.Count + " 个、知识库 " + $created.kbs.Count + " 个")
}

Write-Host ("`n== contract-dag: PASS=" + $script:okN + " FAIL=" + $script:badN + " ==")
if ($script:badN -gt 0) { exit 1 }