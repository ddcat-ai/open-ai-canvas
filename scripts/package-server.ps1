param(
    [string]$OutputDirectory,
    [string]$PythonExecutable = 'python'
)

$ErrorActionPreference = 'Stop'
$sourceRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
if (-not $OutputDirectory) {
    $OutputDirectory = Join-Path $sourceRoot '.local\releases'
}
$outputRoot = [System.IO.Path]::GetFullPath($OutputDirectory)
if ($outputRoot.StartsWith($sourceRoot + [System.IO.Path]::DirectorySeparatorChar, [System.StringComparison]::OrdinalIgnoreCase) -and
    -not $outputRoot.StartsWith((Join-Path $sourceRoot '.local') + [System.IO.Path]::DirectorySeparatorChar, [System.StringComparison]::OrdinalIgnoreCase)) {
    throw 'Inside the project, package output must stay under .local.'
}
$release = Get-Content -LiteralPath (Join-Path $sourceRoot 'SOURCE_RELEASE.json') -Raw | ConvertFrom-Json
$identityJson = & $PythonExecutable (Join-Path $PSScriptRoot 'server-release-info.py') identity
if ($LASTEXITCODE -ne 0) { throw 'A release package requires reviewed committed source.' }
$sourceIdentity = $identityJson | ConvertFrom-Json
if ($sourceIdentity.sourceKind -ne 'git') { throw 'Create release packages from the clean Git worktree.' }
$packageName = "$($release.distribution)-$($release.version)"
$timestamp = Get-Date -Format 'yyyyMMdd-HHmmss'
$stageRoot = Join-Path $outputRoot "$packageName-$timestamp"
$archivePath = Join-Path $outputRoot "$packageName-$timestamp.tar.gz"
if (Test-Path -LiteralPath $stageRoot) {
    throw 'A package staging directory already exists. Choose a new output directory.'
}

$paths = ((& git -C $sourceRoot -c core.quotepath=false ls-files --cached --others --exclude-standard -z) -join "`n").Split([char]0, [System.StringSplitOptions]::RemoveEmptyEntries)
if ($LASTEXITCODE -ne 0) {
    throw 'Cannot enumerate the source files from Git.'
}
$sourceDirectories = @('assets', 'backend', 'docker', 'docs', 'plugin-packages', 'scripts', 'tools', 'web', 'yingce-agent')
$rootFiles = @('.dockerignore', '.env.example', '.env.server.example', '.gitattributes', '.gitignore', 'AGENTS.md',
    'CHANGELOG.md', 'CODE_OF_CONDUCT.md', 'CONTEXT.md', 'CONTRIBUTING.md', 'docker-compose.build.yml',
    'docker-compose.deploy.yml', 'docker-compose.dev.yml', 'docker-compose.local.yml', 'docker-compose.server.yml',
    'docker-compose.server.legacy.yml',
    'docker-compose.yml', 'Dockerfile', 'LICENSE', 'nginx.conf', 'NOTICE', 'README.md', 'SECURITY.md',
    'SOURCE_RELEASE.json', 'VERSION')
$excludeSegments = @('.git', '.local', '.codex', '.agents', '.aws', 'node_modules', '.next',
    '__pycache__', 'backups', 'postgres-data', 'redis-data', 'backend-data', 'web-data')
$entries = [System.Collections.Generic.List[object]]::new()
$utf8 = [System.Text.UTF8Encoding]::new($false)
$strictUtf8 = [System.Text.UTF8Encoding]::new($false, $true)
$textExtensions = @('.sh', '.py', '.go', '.ts', '.tsx', '.js', '.jsx', '.mjs', '.cjs',
    '.json', '.jsonc', '.md', '.mdx', '.css', '.html', '.yml', '.yaml', '.toml',
    '.conf', '.mod', '.sum', '.lock', '.svg')
$textRootFiles = @('.dockerignore', '.env.example', '.env.server.example', '.gitattributes',
    '.gitignore', 'Dockerfile', 'LICENSE', 'NOTICE', 'VERSION')
$normalizedTextFiles = 0
New-Item -ItemType Directory -Path $stageRoot -Force | Out-Null

# Git supplies the source allowlist; runtime data and credentials have a second exclusion gate.
foreach ($relative in ($paths | Sort-Object -Unique)) {
    $relative = $relative.TrimEnd("`r", "`n").Replace('\', '/')
    $segments = $relative.Split('/')
    if ($relative.StartsWith('/') -or $segments -contains '..' -or $relative.Contains(':')) {
        throw "Invalid source path: $relative"
    }
    if (($segments.Count -eq 1 -and $rootFiles -notcontains $relative) -or
        ($segments.Count -gt 1 -and $sourceDirectories -notcontains $segments[0])) {
        continue
    }
    $excluded = $false
    foreach ($segment in $segments) {
        if ($excludeSegments -contains $segment) {
            $excluded = $true
            break
        }
    }
    $leaf = $segments[-1]
    if ($excluded -or $relative.StartsWith('.github/pr-screenshots/') -or $relative.StartsWith('backend/data/') -or
        $relative -match '^plugin-packages/official-payment-(wechat-native|alipay-page|xunhupay|zhifufm|epay)(/backend(/|$)|\.yingce-plugin$)' -or
        $relative -in @('backend/server', 'backend/server.exe', 'backend/migrate-schema', 'backend/migrate-schema.exe') -or
        ($leaf.StartsWith('.env') -and $leaf -notin @('.env.example', '.env.server.example')) -or
        $leaf -eq '.settings-key' -or $leaf -eq 'keys.json' -or
        ($leaf -match '\.(db|db-wal|db-shm|sqlite|sqlite3|dump|backup|log|exe|env|key|pem|pfx|p12|zip|tar|tar\.gz|tgz)$' -and
            $relative -ne 'backend/internal/skills/testdata/storyboard-assistant-5.1.zip')) {
        continue
    }
    $sourcePath = [System.IO.Path]::GetFullPath((Join-Path $sourceRoot $relative))
    if (-not $sourcePath.StartsWith($sourceRoot + [System.IO.Path]::DirectorySeparatorChar, [System.StringComparison]::OrdinalIgnoreCase)) {
        throw "Source path leaves the project: $relative"
    }
    if (-not (Test-Path -LiteralPath $sourcePath -PathType Leaf)) {
        continue
    }
    $item = Get-Item -LiteralPath $sourcePath
    if ($item.Attributes -band [System.IO.FileAttributes]::ReparsePoint) {
        throw "A source link needs manual inspection: $relative"
    }
    $destination = Join-Path $stageRoot $relative
    New-Item -ItemType Directory -Path (Split-Path $destination -Parent) -Force | Out-Null
    $normalizeText = $textExtensions -contains [System.IO.Path]::GetExtension($relative).ToLowerInvariant() -or
        $textRootFiles -contains $relative
    if ($normalizeText) {
        # Normalize only staged UTF-8 source; plugin packages and other binary files retain their bytes.
        $text = [System.IO.File]::ReadAllText($sourcePath, $strictUtf8).Replace("`r`n", "`n")
        if ($text.Contains([char]0)) { throw "A text source contains binary data: $relative" }
        [System.IO.File]::WriteAllText($destination, $text, $utf8)
        $normalizedTextFiles++
    } else {
        Copy-Item -LiteralPath $sourcePath -Destination $destination
    }
    $entries.Add([ordered]@{
        path = $relative
        bytes = (Get-Item -LiteralPath $destination).Length
        sha256 = (Get-FileHash -LiteralPath $destination -Algorithm SHA256).Hash.ToLowerInvariant()
    })
}
if (-not (Test-Path -LiteralPath (Join-Path $stageRoot 'scripts/server-source.sh'))) {
    throw 'The production source deployment script is missing.'
}
$manifest = [ordered]@{
    release = $release
    sourceCommit = $sourceIdentity.sourceCommit
    sourceWorktreeClean = $true
    sourceFiles = $entries.Count
    shellLineEndings = 'LF'
    textNormalization = [ordered]@{
        encoding = 'UTF-8-without-BOM'
        lineEndings = 'LF'
        extensions = $textExtensions
        rootFiles = $textRootFiles
        files = $normalizedTextFiles
    }
    paymentProviders = 'rebuilt-from-source-by-backend-Dockerfile'
    files = $entries
}
$finalIdentityJson = & $PythonExecutable (Join-Path $PSScriptRoot 'server-release-info.py') identity
if ($LASTEXITCODE -ne 0) { throw 'Source changed while staging the release.' }
$finalIdentity = $finalIdentityJson | ConvertFrom-Json
if ($finalIdentity.sourceCommit -ne $sourceIdentity.sourceCommit -or
    $finalIdentity.version -ne $sourceIdentity.version) {
    throw 'Source identity changed while staging the release.'
}
[System.IO.File]::WriteAllText(
    (Join-Path $stageRoot 'SOURCE_FILES.json'),
    ($manifest | ConvertTo-Json -Depth 12).Replace("`r`n", "`n") + "`n",
    $utf8
)
& $PythonExecutable (Join-Path $PSScriptRoot 'package-server-archive.py') --staging $stageRoot --output $archivePath
if ($LASTEXITCODE -ne 0) {
    throw 'Source archive creation failed.'
}
$digest = (Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
[System.IO.File]::WriteAllText($archivePath + '.sha256', "$digest  $([System.IO.Path]::GetFileName($archivePath))`n", $utf8)
[ordered]@{
    archive = $archivePath
    sha256 = $digest
    files = $entries.Count
    bytes = (Get-Item -LiteralPath $archivePath).Length
    staging = $stageRoot
    sourceCommit = $sourceIdentity.sourceCommit
} | ConvertTo-Json
