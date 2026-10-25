# check-pages.ps1 — 前端页面「逐页联调就绪度」审计（静态）：路由 / api / mock / 双语 i18n key 对齐。
# 用法：pwsh -File internal/deploy/rag/tools/check-pages.ps1
$ErrorActionPreference = "Stop"
$root = (Resolve-Path (Join-Path $PSScriptRoot "..\..\..\..")).Path
$pagesDir = Join-Path $root "web\src\pages"

function Get-Keys($obj, $prefix) {
  $out = New-Object System.Collections.Generic.List[string]
  if ($null -eq $obj) { return $out }
  foreach ($p in $obj.PSObject.Properties) {
    $k = if ($prefix) { "$prefix.$($p.Name)" } else { $p.Name }
    if ($p.Value -is [System.Management.Automation.PSCustomObject]) { Get-Keys $p.Value $k | ForEach-Object { $out.Add($_) } }
    else { $out.Add($k) }
  }
  return $out
}

$issues = New-Object System.Collections.Generic.List[string]
$rows = New-Object System.Collections.Generic.List[object]
foreach ($dir in (Get-ChildItem $pagesDir -Directory | Where-Object { $_.Name -like "rag*" })) {
  $name = $dir.Name
  $hasRoute = Test-Path (Join-Path $dir.FullName "route.tsx")
  $hasApi   = Test-Path (Join-Path $dir.FullName "api.ts")
  $mocks    = @(Get-ChildItem $dir.FullName -Filter "*.mock.ts" -Recurse -ErrorAction SilentlyContinue)
  $zh = Join-Path $dir.FullName "locales\zh-CN.json"
  $en = Join-Path $dir.FullName "locales\en-US.json"
  $paths = @()
  if ($hasRoute) {
    $rt = Get-Content -Raw (Join-Path $dir.FullName "route.tsx")
    $paths = [regex]::Matches($rt, "path:\s*'([^']+)'") | ForEach-Object { $_.Groups[1].Value }
    if (-not $paths) { $paths = [regex]::Matches($rt, 'path:\s*"([^"]+)"') | ForEach-Object { $_.Groups[1].Value } }
  }
  $i18nOk = "n/a"
  if ((Test-Path $zh) -and (Test-Path $en)) {
    $zk = Get-Keys (Get-Content -Raw -Encoding UTF8 $zh | ConvertFrom-Json) ""
    $ek = Get-Keys (Get-Content -Raw -Encoding UTF8 $en | ConvertFrom-Json) ""
    $missEn = @($zk | Where-Object { $_ -notin $ek })
    $missZh = @($ek | Where-Object { $_ -notin $zk })
    $i18nOk = if ($missEn.Count -eq 0 -and $missZh.Count -eq 0) { "OK" } else { "DIFF" }
    if ($missEn.Count) { $issues.Add("[$name] en-US 缺 key: " + ($missEn -join ", ")) }
    if ($missZh.Count) { $issues.Add("[$name] zh-CN 缺 key: " + ($missZh -join ", ")) }
  } else { $issues.Add("[$name] 缺少 locales/zh-CN.json 或 en-US.json") }
  if (-not $hasRoute) { $issues.Add("[$name] 缺少 route.tsx") }
  if (-not $hasApi)   { $issues.Add("[$name] 缺少 api.ts") }
  if ($mocks.Count -eq 0) { $issues.Add("[$name] 缺少 *.mock.ts") }
  $rows.Add([pscustomobject]@{ 页面 = $name; route = $hasRoute; api = $hasApi; mock = ($mocks.Count -gt 0); i18n = $i18nOk; routes = ($paths -join ",") })
}
$rows | Format-Table -AutoSize
Write-Host ("页面数: {0}；问题数: {1}" -f $rows.Count, $issues.Count)
if ($issues.Count) { $issues | ForEach-Object { Write-Host (" - " + $_) } }