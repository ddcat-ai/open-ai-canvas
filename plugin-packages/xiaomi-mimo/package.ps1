param(
  [string]$Bun = 'D:\yinghua\.local\tools\bun-windows-x64-baseline\bun.exe',
  [switch]$TTSOnly
)
$ErrorActionPreference = 'Stop'
$generatorArgs = @(if ($TTSOnly) { '--tts-only' })
& $Bun (Join-Path $PSScriptRoot 'source.mjs') @generatorArgs
if ($LASTEXITCODE -ne 0) { throw 'Manifest generation failed' }
& $Bun (Join-Path $PSScriptRoot 'validate.mjs')
if ($LASTEXITCODE -ne 0) { throw 'Schema examples failed' }
Add-Type -AssemblyName System.IO.Compression
function Write-Package([string]$Target, $Files) {
  $resolved = [System.IO.Path]::GetFullPath($Target)
  $expectedParent = [System.IO.Path]::GetFullPath((Split-Path $PSScriptRoot -Parent))
  $combinedParent = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot 'combined'))
  if ([System.IO.Path]::GetDirectoryName($resolved) -ne $expectedParent -and [System.IO.Path]::GetDirectoryName($resolved) -ne $combinedParent) { throw 'Unexpected package target directory' }
  $stream = [System.IO.File]::Open($resolved, [System.IO.FileMode]::Create)
  try {
    $archive = [System.IO.Compression.ZipArchive]::new($stream, [System.IO.Compression.ZipArchiveMode]::Create)
    try {
      foreach ($item in $Files) {
        $entry = $archive.CreateEntry($item.Name, [System.IO.Compression.CompressionLevel]::Optimal)
        $entry.LastWriteTime = [DateTimeOffset]::new(2026, 1, 1, 0, 0, 0, [TimeSpan]::Zero)
        $output = $entry.Open()
        try {
          $input = [System.IO.File]::OpenRead($item.Source)
          try { $input.CopyTo($output) } finally { $input.Dispose() }
        } finally { $output.Dispose() }
      }
    } finally { $archive.Dispose() }
  } finally { $stream.Dispose() }
}
$shared = @(@{ Name = 'README.md'; Source = (Join-Path $PSScriptRoot 'README.md') })
foreach ($file in (Get-ChildItem (Join-Path $PSScriptRoot 'docs') -File -Recurse | Sort-Object FullName)) {
  $shared += @{ Name = $file.FullName.Substring($PSScriptRoot.TrimEnd('\').Length + 1).Replace('\', '/'); Source = $file.FullName }
}
New-Item -ItemType Directory -Path (Join-Path $PSScriptRoot 'combined') -Force | Out-Null
$compound = Join-Path $PSScriptRoot 'combined/xiaomi-mimo.yingce-plugin'
Write-Package $compound (@(@{Name='manifest.json'; Source=(Join-Path $PSScriptRoot 'manifest.json')}) + $shared)
$outer = @(@{Name='README.md'; Source=(Join-Path $PSScriptRoot 'split/README.md')})
$artifacts = @($compound)
foreach ($id in @('xiaomi-mimo-chat','xiaomi-mimo-responses','xiaomi-mimo-anthropic','xiaomi-mimo-asr','xiaomi-mimo-tts')) {
  $single = Join-Path $PSScriptRoot ('../' + $id + '.yingce-plugin')
  if (!$TTSOnly -or $id -eq 'xiaomi-mimo-tts') {
    $singleShared = @($shared | Where-Object { $_.Name -ne 'docs/interface.md' })
    $singleShared += @{Name='docs/interface.md'; Source=(Join-Path $PSScriptRoot ('split/' + $id + '.interface.md'))}
    Write-Package $single (@(@{Name='manifest.json'; Source=(Join-Path $PSScriptRoot ('split/' + $id + '.json'))}) + $singleShared)
  }
  if ($TTSOnly -and $id -eq 'xiaomi-mimo-tts') {
    $ttsMirror = Join-Path $PSScriptRoot '../xiaomi-mimo-all-models/xiaomi-mimo-tts.yingce-plugin'
    Copy-Item -LiteralPath $single -Destination $ttsMirror
  }
  $outer += @{Name=($id + '.yingce-plugin'); Source=[System.IO.Path]::GetFullPath($single)}
  $artifacts += $single
}
$zip = Join-Path $PSScriptRoot '../xiaomi-mimo-all-models.zip'
Write-Package $zip $outer
$artifacts += $zip
$freeze = @()
foreach ($artifact in $artifacts) {
  $hash = Get-FileHash -LiteralPath $artifact -Algorithm SHA256
  $relative = if ([System.IO.Path]::GetDirectoryName($hash.Path) -eq [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot 'combined'))) { 'combined/' + [System.IO.Path]::GetFileName($hash.Path) } else { '../' + [System.IO.Path]::GetFileName($hash.Path) }
  $freeze += $hash.Hash.ToLowerInvariant() + '  ' + $relative
}
[System.IO.File]::WriteAllText((Join-Path $PSScriptRoot 'FREEZE.sha256'), ($freeze -join "`n") + "`n", [System.Text.UTF8Encoding]::new($false))
$freeze | Write-Output
