# visual-diff.ps1 —— 逐页截图的视觉基线对比（像素级，阈值可配）。
# 基线：verify-pages.ps1 -UpdateBaseline 生成；之后每次 verify 自动对比，超阈值退出码 1。
# 依赖：Windows 自带 System.Drawing（无需安装任何包）。
param(
  [Parameter(Mandatory = $true)][string]$BaselineDir,
  [Parameter(Mandatory = $true)][string]$CurrentDir,
  [string]$OutFile,
  [double]$Threshold = 0.01,
  [int]$SampleStep = 3
)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing

if (-not (Test-Path $BaselineDir)) { throw "基线目录不存在: $BaselineDir" }
if (-not (Test-Path $CurrentDir)) { throw "当前截图目录不存在: $CurrentDir" }
if (-not $OutFile) { $OutFile = Join-Path $CurrentDir 'visual-diff.json' }

function Get-Argb($path) {
  $src = [System.Drawing.Bitmap]::FromFile($path)
  try {
    $bmp = New-Object System.Drawing.Bitmap($src.Width, $src.Height, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    try { $g.DrawImage($src, 0, 0, $src.Width, $src.Height) } finally { $g.Dispose() }
    $rect = New-Object System.Drawing.Rectangle(0, 0, $bmp.Width, $bmp.Height)
    $data = $bmp.LockBits($rect, [System.Drawing.Imaging.ImageLockMode]::ReadOnly, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
    try {
      $bytes = New-Object byte[] ($data.Stride * $data.Height)
      [System.Runtime.InteropServices.Marshal]::Copy($data.Scan0, $bytes, 0, $bytes.Length)
      return @{ Width = $bmp.Width; Height = $bmp.Height; Stride = $data.Stride; Bytes = $bytes }
    } finally { $bmp.UnlockBits($data); $bmp.Dispose() }
  } finally { $src.Dispose() }
}

$results = New-Object System.Collections.ArrayList
$fail = 0
$files = Get-ChildItem -Path $BaselineDir -Filter *.png -File | Sort-Object Name
if ($files.Count -eq 0) { throw "基线目录没有 PNG: $BaselineDir" }

foreach ($f in $files) {
  $curPath = Join-Path $CurrentDir $f.Name
  if (-not (Test-Path $curPath)) {
    [void]$results.Add([pscustomobject]@{ Name = $f.Name; Status = 'missing'; DiffRatio = 1.0; Width = 0; Height = 0 })
    $fail++
    continue
  }
  try {
    $base = Get-Argb $f.FullName
    $cur = Get-Argb $curPath
    if ($base.Width -ne $cur.Width -or $base.Height -ne $cur.Height) {
      [void]$results.Add([pscustomobject]@{ Name = $f.Name; Status = 'size-mismatch'; DiffRatio = 1.0; Width = $cur.Width; Height = $cur.Height })
      $fail++
      continue
    }
    $diff = 0
    $total = 0
    $step = [Math]::Max(1, $SampleStep)
    for ($y = 0; $y -lt $base.Height; $y += $step) {
      $row = $y * $base.Stride
      for ($x = 0; $x -lt $base.Width; $x += $step) {
        $i = $row + ($x * 4)
        $total++
        # BGRA：任一分量差 > 8 视为不同像素（忽略抗锯齿细微差异）
        if ([Math]::Abs([int]$base.Bytes[$i] - [int]$cur.Bytes[$i]) -gt 8 -or
            [Math]::Abs([int]$base.Bytes[$i + 1] - [int]$cur.Bytes[$i + 1]) -gt 8 -or
            [Math]::Abs([int]$base.Bytes[$i + 2] - [int]$cur.Bytes[$i + 2]) -gt 8) {
          $diff++
        }
      }
    }
    $ratio = if ($total -gt 0) { [double]$diff / [double]$total } else { 0.0 }
    $status = if ($ratio -gt $Threshold) { 'diff' } else { 'ok' }
    if ($status -eq 'diff') { $fail++ }
    [void]$results.Add([pscustomobject]@{ Name = $f.Name; Status = $status; DiffRatio = [Math]::Round($ratio, 6); Threshold = $Threshold })
  } catch {
    [void]$results.Add([pscustomobject]@{ Name = $f.Name; Status = 'error'; DiffRatio = 1.0; Error = $_.Exception.Message })
    $fail++
  }
}

$report = [pscustomobject]@{
  BaselineDir = (Resolve-Path $BaselineDir).Path
  CurrentDir  = (Resolve-Path $CurrentDir).Path
  Threshold   = $Threshold
  SampleStep  = $SampleStep
  Total       = $files.Count
  Failed      = $fail
  Items       = $results
}
$json = $report | ConvertTo-Json -Depth 5
[IO.File]::WriteAllText($OutFile, $json, (New-Object System.Text.UTF8Encoding($false)))
foreach ($r in $results) {
  Write-Host ("  " + $r.Name + " :: " + $r.Status + " diff=" + $r.DiffRatio)
}
Write-Host ("visual-diff: pages=" + $files.Count + " failed=" + $fail + " threshold=" + $Threshold + " -> " + $OutFile)
if ($fail -gt 0) { exit 1 }
exit 0
