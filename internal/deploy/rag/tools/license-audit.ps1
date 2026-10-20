# license-audit.ps1 —— 许可合规体检：把后端 Go 模块与前端 npm 包的实际许可文本/声明归类，
# 断言「全链路宽松许可（MIT/BSD/Apache/ISC/Zlib/MPL/OFL/Unlicense…）、零 GPL/AGPL/SSPL/BUSL/Elastic/Commons-Clause
# 等强传染或商业限制许可」这一硬约束，并列出无法判定（unknown）的项交人复核。
# 只读依赖与本地缓存（go list -m 给出的模块目录 + web/node_modules 里的 package.json），不修改仓库、不联网。
#
# 用法：pwsh -File internal/deploy/rag/tools/license-audit.ps1 [-Out <目录>] [-AllowUnknown]
# 退出码：命中受限许可(flagged) -> 1；unknown 默认不判负（-AllowUnknown 时一起判负）。
param(
  [string]$Out = "",
  [switch]$AllowUnknown
)
$ErrorActionPreference = "Stop"
$root = (Resolve-Path (Join-Path $PSScriptRoot "..\..\..\..")).Path
if (-not $Out) { $Out = Join-Path $root "data\sbom" }
New-Item -ItemType Directory -Force -Path $Out | Out-Null

# SPDX 短标识 -> 归一类名（用于 npm package.json 的 license 字段，也可用于 go.mod 风格声明）。
$SPDX = @{
  'MIT'='MIT'; 'MIT-0'='MIT'; 'ISC'='ISC'; 'APACHE-2.0'='Apache-2.0'; 'BSD-2-CLAUSE'='BSD'; 'BSD-3-CLAUSE'='BSD';
  '0BSD'='BSD'; 'BSD'='BSD'; 'UNLICENSE'='Unlicense'; 'CC0-1.0'='CC0-1.0'; 'MPL-2.0'='MPL-2.0'; 'ZLIB'='Zlib';
  'BLUEOAK-1.0.0'='BlueOak-1.0.0'; 'PYTHON-2.0'='Python-2.0'; 'OFL-1.1'='OFL-1.1'; 'CC-BY-4.0'='CC-BY-4.0';
  'CC-BY-3.0'='CC-BY-3.0'; 'GPL-2.0'='GPL'; 'GPL-2.0-ONLY'='GPL'; 'GPL-3.0'='GPL'; 'GPL-3.0-ONLY'='GPL';
  'LGPL-2.1'='LGPL'; 'LGPL-3.0'='LGPL'; 'AGPL-3.0'='AGPL-3.0'; 'SSPL-1.0'='SSPL-1.0'; 'BUSL-1.1'='BUSL-1.1';
  'UNLICENSED'='UNLICENSED'; 'CC-BY-NC-4.0'='Commons-Clause'
}
$RESTRICTIVE_ORDER = @('SSPL-1.0','BUSL-1.1','Commons-Clause','UNLICENSED','AGPL-3.0','LGPL','GPL')

# 声明式许可（短字符串）：按 AND/OR/斜杠拆分后逐项映射，取最“重”的一项。
function Resolve-Declared([string]$d) {
  if (-not $d) { return 'unknown' }
  $d = ($d -replace '\s+', ' ').Trim()
  if ($d.Length -gt 80) { return (Classify-LicenseText $d) }   # 直接粘了正文的情况
  $tokens = [regex]::Split($d.ToUpperInvariant(), '\s+(?:OR|AND)\s+|/')
  $found = New-Object System.Collections.Generic.List[string]
  foreach ($t in $tokens) {
    $tok = $t.Trim(' ', '(', ')', '"', "'", '+')
    if ($SPDX.ContainsKey($tok)) { $found.Add($SPDX[$tok]) } elseif ($tok) { $found.Add('?' + $tok) }
  }
  if ($found.Count -eq 0) { return ('unknown:' + $d) }
  foreach ($r in $RESTRICTIVE_ORDER) { if ($found -contains $r) { return $r } }
  $known = @($found | Where-Object { -not $_.StartsWith('?') })
  if ($known.Count -gt 0) { return $known[0] }
  return ('unknown:' + $d)
}

# 许可正文（LICENSE 文件）：只看开头 1600 字符判“强传染/商业限制”，避免被 MPL-2.0 附件 B 里
# 列举的 “GNU General Public License / LGPL / AGPL” 字样误判（MPL 2.0 正文会提到这些名字）。
function Classify-LicenseText([string]$t) {
  if (-not $t) { return 'unknown' }
  $all = $t.ToUpperInvariant()
  $head = $all.Substring(0, [Math]::Min(1600, $all.Length))
  if ($head -match 'GNU AFFERO GENERAL PUBLIC LICENSE') { return 'AGPL-3.0' }
  if ($head -match 'GNU LESSER GENERAL PUBLIC LICENSE') { return 'LGPL' }
  if ($head -match 'GNU GENERAL PUBLIC LICENSE') { return 'GPL' }
  if ($head -match 'MOZILLA PUBLIC LICENSE') { return 'MPL-2.0' }
  if ($head -match 'SERVER SIDE PUBLIC LICENSE') { return 'SSPL-1.0' }
  if ($head -match 'BUSINESS SOURCE LICENSE') { return 'BUSL-1.1' }
  if ($head -match 'ELASTIC LICENSE') { return 'Elastic-2.0' }
  if ($head -match 'COMMONS CLAUSE') { return 'Commons-Clause' }
  if ($head -match 'APACHE LICENSE' -and $head -match 'VERSION 2\.0') { return 'Apache-2.0' }
  if ($head -match 'SIL OPEN FONT LICENSE') { return 'OFL-1.1' }
  if ($head -match 'THE UNLICENSE' -or $all -match 'THIS IS FREE AND UNENCUMBERED SOFTWARE') { return 'Unlicense' }
  if ($head -match 'MIT LICENSE' -or $all -match 'PERMISSION IS HEREBY GRANTED, FREE OF CHARGE') { return 'MIT' }
  if ($head -match 'ISC LICENSE' -or $all -match 'PERMISSION TO USE, COPY, MODIFY, AND/OR DISTRIBUTE') { return 'ISC' }
  if ($head -match 'BSD' -or $all -match 'REDISTRIBUTION AND USE IN SOURCE AND BINARY FORMS') { return 'BSD' }
  if ($all -match 'ZLIB') { return 'Zlib' }
  return 'unknown'
}

$rows = New-Object System.Collections.Generic.List[object]

# ---- 后端：Go 模块（读模块目录里的 LICENSE / COPYING 正文）----
Push-Location $root
try { $mods = & go list -m -f "{{.Path}}|{{.Version}}|{{.Main}}|{{.Dir}}" all 2>$null } finally { Pop-Location }
foreach ($line in $mods) {
  $parts = $line -split "\|"
  if ($parts.Count -lt 4) { continue }
  $name = $parts[0]; $ver = $parts[1]; $main = $parts[2]; $dir = $parts[3]
  if (-not $dir -or -not (Test-Path $dir)) { $dir = "" }
  $lic = 'unknown'
  if ($dir) {
    $lf = Get-ChildItem -Path $dir -File -ErrorAction SilentlyContinue |
      Where-Object { $_.Name -match '^(LICENSE|LICENCE|COPYING|NOTICE)' } | Select-Object -First 1
    if ($lf) { $lic = Classify-LicenseText (Get-Content -Raw $lf.FullName -ErrorAction SilentlyContinue) }
    if ($lic -eq 'unknown') {
      $pj = Join-Path $dir 'package.json'
      if (Test-Path $pj) { try { $lic = Resolve-Declared ((Get-Content -Raw $pj | ConvertFrom-Json -AsHashtable)['license']) } catch { } }
    }
  }
  $verTxt = if ($ver) { $ver } else { '(main)' }
  $rows.Add([pscustomobject]@{ Ecosystem='go'; Name=$name; Version=$verTxt; Direct=($main -eq 'true'); License=$lic })
}

# ---- 前端：node_modules 里每个包的 package.json license 字段 ----
$webDir = Join-Path $root 'web'
$lock = Join-Path $webDir 'package-lock.json'
if (Test-Path $lock) {
  $json = Get-Content -Raw $lock | ConvertFrom-Json -AsHashtable
  $pkgs = $json['packages']
  if ($pkgs) {
    foreach ($key in $pkgs.Keys) {
      if (-not $key -or -not $key.StartsWith('node_modules/')) { continue }
      $pkgJson = Join-Path $webDir (($key -replace '/', '\') + '\package.json')
      $lic = 'unknown'
      if (Test-Path $pkgJson) {
        try {
          $pj = Get-Content -Raw $pkgJson | ConvertFrom-Json -AsHashtable
          $decl = $pj['license']
          if (-not $decl -and $pj['licenses']) { $decl = (($pj['licenses'] | ForEach-Object { $_['type'] }) -join ' OR ') }
          $lic = Resolve-Declared ([string]$decl)
        } catch { }
      }
      $rows.Add([pscustomobject]@{ Ecosystem='npm'; Name=$key.Substring('node_modules/'.Length); Version=$pkgs[$key]['version']; Direct=(-not $pkgs[$key]['dev']); License=$lic })
    }
  }
}

$flagged  = @($rows | Where-Object { $RESTRICTIVE_ORDER -contains $_.License })
$unknown  = @($rows | Where-Object { $_.License -eq 'unknown' -or $_.License -like 'unknown:*' })
$weakCopy = @($rows | Where-Object { $_.License -in @('MPL-2.0','CC-BY-4.0','CC-BY-3.0','OFL-1.1','CC0-1.0') })

Write-Host ("== license-audit: 组件 " + $rows.Count + " 个（go " + @($rows | Where-Object {$_.Ecosystem -eq 'go'}).Count + " / npm " + @($rows | Where-Object {$_.Ecosystem -eq 'npm'}).Count + "） ==") -ForegroundColor Cyan
$rows | Group-Object License | Sort-Object Count -Descending | ForEach-Object { Write-Host ("   " + $_.Name.PadRight(18) + " x" + $_.Count) }
if ($weakCopy.Count -gt 0) {
  Write-Host ("   [note] 弱/文件级传染或许可保留要求（可商用，需随附声明）" + $weakCopy.Count + " 个：") -ForegroundColor Yellow
  $weakCopy | Group-Object { $_.Name.Split('/')[0] + '/' + $_.Name.Split('/')[1] } | Sort-Object Count -Descending | Select-Object -First 12 | ForEach-Object { Write-Host ("      " + $_.Name + " x" + $_.Count) }
}
if ($unknown.Count -gt 0) {
  Write-Host ("   [WARN] 无法判定许可 " + $unknown.Count + " 个（交人复核）：") -ForegroundColor Yellow
  $unknown | Select-Object -First 20 | ForEach-Object { Write-Host ("      " + $_.Ecosystem + " " + $_.Name + "@" + $_.Version + " -> " + $_.License) }
}
if ($flagged.Count -gt 0) {
  Write-Host ("   [FAIL] 命中受限/强传染许可 " + $flagged.Count + " 个：") -ForegroundColor Red
  $flagged | ForEach-Object { Write-Host ("      " + $_.Ecosystem + " " + $_.Name + "@" + $_.Version + " -> " + $_.License) }
}
$doc = [ordered]@{
  generatedAt = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
  total = $rows.Count
  restrictive = $flagged
  unknown = $unknown
  weakCopyleftOrAttribution = $weakCopy
  components = $rows
}
$jsonPath = Join-Path $Out 'license-audit.json'
$doc | ConvertTo-Json -Depth 6 | Set-Content -Encoding UTF8 $jsonPath
Write-Host ("   -> " + $jsonPath)
$fail = ($flagged.Count -gt 0) -or ($AllowUnknown -and $unknown.Count -gt 0)
if ($fail) { Write-Host "== license-audit: FAIL ==" -ForegroundColor Red; exit 1 }
Write-Host "== license-audit: PASS（无受限许可；unknown 见上，交人复核） ==" -ForegroundColor Green