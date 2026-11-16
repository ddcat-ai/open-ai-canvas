$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.IO.Compression
$packageTarget = Join-Path (Split-Path -Parent $PSScriptRoot) 'km-kemei-wan3-video.yingce-plugin'
$packageStream = [System.IO.File]::Open($packageTarget, [System.IO.FileMode]::Create)
try {
    $packageArchive = [System.IO.Compression.ZipArchive]::new($packageStream, [System.IO.Compression.ZipArchiveMode]::Create)
    try {
        foreach ($entryName in @('manifest.json', 'README.md', 'docs/interface.md', 'docs/options.schema.json')) {
            $archiveEntry = $packageArchive.CreateEntry($entryName)
            $archiveEntry.LastWriteTime = [datetimeoffset]'2000-01-01T00:00:00Z'
            $entryStream = $archiveEntry.Open()
            $sourceStream = [System.IO.File]::OpenRead((Join-Path $PSScriptRoot $entryName))
            try { $sourceStream.CopyTo($entryStream) }
            finally { $sourceStream.Dispose(); $entryStream.Dispose() }
        }
    }
    finally { $packageArchive.Dispose() }
}
finally { $packageStream.Dispose() }
Write-Output $packageTarget
(Get-FileHash -LiteralPath $packageTarget -Algorithm SHA256).Hash
