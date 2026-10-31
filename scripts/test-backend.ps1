param(
    [int]$AppShards = 4
)

$ErrorActionPreference = 'Stop'
$backend = Join-Path $PSScriptRoot '..\backend'
Push-Location $backend
try {
    if ($AppShards -lt 1) { throw 'AppShards must be at least 1' }

    $listed = & go test -list '^(Test|Example|Fuzz)[A-Za-z0-9_]*$' ./internal/app
    if ($LASTEXITCODE -ne 0) { throw 'cannot list internal/app tests' }
    $names = $listed | Where-Object { $_ -match '^(Test|Example|Fuzz)[A-Za-z0-9_]*$' }
    if (-not $names) { throw 'internal/app test list is empty' }

    $failed = @()
    $chunks = @()
    for ($shard = 0; $shard -lt $AppShards; $shard++) { $chunks += ,@() }
    for ($index = 0; $index -lt $names.Count; $index++) {
        $chunks[$index % $AppShards] += $names[$index]
    }
    for ($shard = 0; $shard -lt $AppShards; $shard++) {
        $chunk = @($chunks[$shard])
        if ($chunk.Count -eq 0) { continue }
        $pattern = '^(' + (($chunk | ForEach-Object { [regex]::Escape($_) }) -join '|') + ')$'
        Write-Host "[app $($shard + 1)/$AppShards] $($chunk.Count) tests"
        & go test -count=1 -timeout=20m -run $pattern ./internal/app
        if ($LASTEXITCODE -ne 0) { $failed += "app-$($shard + 1)" }
    }

    $packages = @(& go list ./... | Where-Object { $_ -ne 'yingce/backend/internal/app' })
    Write-Host "[rest] $($packages.Count) packages"
    & go test -count=1 -timeout=20m $packages
    if ($LASTEXITCODE -ne 0) { $failed += 'rest' }

    if ($failed.Count -gt 0) {
        throw "backend test shards failed: $($failed -join ', ')"
    }
    Write-Host 'backend tests passed'
} finally {
    Pop-Location
}
