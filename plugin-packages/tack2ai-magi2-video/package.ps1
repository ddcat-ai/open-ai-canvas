$ErrorActionPreference = 'Stop'
node (Join-Path $PSScriptRoot 'source.mjs')
if ($LASTEXITCODE -ne 0) { throw 'Failed to generate the manifest' }
node (Join-Path (Split-Path -Parent $PSScriptRoot) 'embed-documentation.mjs') tack2ai-magi2-video
if ($LASTEXITCODE -ne 0) { throw 'Failed to embed the documentation' }

Add-Type -AssemblyName System.IO.Compression
$target = Join-Path (Split-Path -Parent $PSScriptRoot) 'tack2ai-magi2-video.yingce-plugin'
$stream = [IO.File]::Create($target)
try {
    $archive = [IO.Compression.ZipArchive]::new($stream, [IO.Compression.ZipArchiveMode]::Create)
    try {
        foreach ($name in @('manifest.json', 'README.md', 'docs/interface.md')) {
            $entry = $archive.CreateEntry($name)
            $entry.LastWriteTime = [datetimeoffset]'2000-01-01T00:00:00Z'
            $entryStream = $entry.Open()
            try {
                $source = [IO.File]::OpenRead((Join-Path $PSScriptRoot $name))
                try { $source.CopyTo($entryStream) }
                finally { $source.Dispose() }
            }
            finally { $entryStream.Dispose() }
        }
    }
    finally { $archive.Dispose() }
}
finally { $stream.Dispose() }
Get-Item -LiteralPath $target
