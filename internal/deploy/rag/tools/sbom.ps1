# sbom.ps1 — 生成 nexRag 软件物料清单（SBOM）：后端 Go 模块 + 前端 npm 包。
# 用法：pwsh -File internal/deploy/rag/tools/sbom.ps1 [-Out <目录>]
# 这是「发行物料」脚本，只读取依赖清单、不修改仓库；许可证列需人工/上游核对，这里给出可追溯的名称与版本。
param(
  [string]$Out = ""
)
$ErrorActionPreference = "Stop"
$root = (Resolve-Path (Join-Path $PSScriptRoot "..\..\..\..")).Path
if (-not $Out) { $Out = Join-Path $root "data\sbom" }
New-Item -ItemType Directory -Force -Path $Out | Out-Null

# ---- 后端：Go 模块 ----
$rows = New-Object System.Collections.Generic.List[object]
Push-Location $root
try {
  $mods = & go list -m -f "{{.Path}}|{{.Version}}|{{.Main}}" all 2>$null
  foreach ($line in $mods) {
    $parts = $line -split "\|"
    if ($parts.Count -lt 2) { continue }
    $rows.Add([pscustomobject]@{ Ecosystem = "go"; Name = $parts[0]; Version = ($(if ($parts[1]) { $parts[1] } else { "(main)" })); Direct = ($parts[2] -eq "true") })
  }
} finally { Pop-Location }

# ---- 前端：package-lock.json（v3 的 packages 映射）----
$lock = Join-Path $root "web\package-lock.json"
if (Test-Path $lock) {
  $json = Get-Content -Raw $lock | ConvertFrom-Json -AsHashtable
  $pkgs = $json["packages"]
  if ($pkgs) {
    foreach ($key in $pkgs.Keys) {
      if (-not $key -or -not $key.StartsWith("node_modules/")) { continue }
      $name = $key.Substring("node_modules/".Length)
      $ver = $pkgs[$key]["version"]
      $rows.Add([pscustomobject]@{ Ecosystem = "npm"; Name = $name; Version = $ver; Direct = (-not $pkgs[$key]["dev"]) })
    }
  }
}

$stamp = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
$doc = [ordered]@{
  bomFormat = "nexRag-SBOM/1.0"
  generatedAt = $stamp
  root = $root
  components = $rows
}
$jsonPath = Join-Path $Out "sbom.json"
$csvPath  = Join-Path $Out "sbom.csv"
$doc | ConvertTo-Json -Depth 6 | Set-Content -Encoding UTF8 $jsonPath
$rows | Export-Csv -NoTypeInformation -Encoding UTF8 $csvPath
Write-Host ("SBOM: {0} 个组件 -> {1} / {2}" -f $rows.Count, $jsonPath, $csvPath)