param([string]$Go = 'D:\yinghua\.local\tools\go\bin\go.exe')
$ErrorActionPreference = 'Stop'
$root = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../..'))
$backend = Join-Path $root 'backend'
$virtualEntry = Join-Path $backend 'cmd/server/main.go'
$source = Join-Path $PSScriptRoot 'verify-package.go'
$overlay = Join-Path ([System.IO.Path]::GetTempPath()) ('mimo-overlay-' + [guid]::NewGuid().ToString('N') + '.json')
$mapping = @{}
$mapping[$virtualEntry] = $source
$json = @{ Replace = $mapping } | ConvertTo-Json -Depth 5
[System.IO.File]::WriteAllText($overlay, $json, [System.Text.UTF8Encoding]::new($false))
Push-Location $backend
try {
  & $Go run '-overlay' $overlay './cmd/server/main.go'
  if ($LASTEXITCODE -ne 0) { throw 'Go package load verification failed' }
} finally {
  Pop-Location
  # The path was created above in the OS temporary directory for this invocation.
  if ([System.IO.Path]::GetFullPath($overlay).StartsWith([System.IO.Path]::GetFullPath([System.IO.Path]::GetTempPath()))) { Remove-Item -LiteralPath $overlay -Force }
}
