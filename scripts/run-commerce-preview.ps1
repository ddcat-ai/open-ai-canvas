param(
    [Parameter(Mandatory = $true)]
    [ValidateSet('Backend', 'Web')]
    [string]$Service
)

$ErrorActionPreference = 'Stop'
$previewRoot = Split-Path -Parent $PSScriptRoot
$workspaceRoot = Split-Path -Parent $previewRoot
$previewCache = Join-Path $previewRoot '.local/cache/commerce-preview'
New-Item -ItemType Directory -Force -Path $previewCache | Out-Null

if ($Service -eq 'Web') {
    if (-not (Get-Command bun -ErrorAction SilentlyContinue)) {
        throw '缺少 Bun，请先配置项目前端运行环境。'
    }
    Set-Location (Join-Path $previewRoot 'web')
    $env:VITE_API_PROXY_TARGET = 'http://127.0.0.1:8080'
    Remove-Item Env:VITE_CANVAS_BACKEND_URL -ErrorAction SilentlyContinue
    & bun run dev --host 127.0.0.1 --port 3000 --strictPort
    exit $LASTEXITCODE
}

$previewGo = Get-Command go -ErrorAction SilentlyContinue
$previewGcc = Get-Command gcc -ErrorAction SilentlyContinue
if (-not $previewGo) {
    $goCandidate = Join-Path $workspaceRoot '_tools/go126/go/bin/go.exe'
    if (-not (Test-Path $goCandidate)) {
        throw '缺少 Go 1.26.10，请先配置编译环境或将其加入 PATH。'
    }
    $previewGoPath = $goCandidate
} else {
    $previewGoPath = $previewGo.Source
}
if (-not $previewGcc) {
    $compilerRoot = Join-Path $workspaceRoot '.local/tools'
    $compilerCandidate = Get-ChildItem -Path $compilerRoot -Filter 'gcc.exe' -Recurse -File -ErrorAction SilentlyContinue | Select-Object -First 1
    if (-not $compilerCandidate) {
        throw '本地 SQLite 需要 C 编译器，请先将 gcc 加入 PATH。'
    }
    $previewGccPath = $compilerCandidate.FullName
} else {
    $previewGccPath = $previewGcc.Source
}

$env:PATH = (Split-Path -Parent $previewGoPath) + ';' + (Split-Path -Parent $previewGccPath) + ';' + $env:PATH
$env:CC = $previewGccPath
$env:CGO_ENABLED = '1'
$existingGoCache = Join-Path $workspaceRoot '_tools/gocache'
$env:GOCACHE = if (Test-Path $existingGoCache) { $existingGoCache } else { Join-Path $previewCache 'go-build' }
$env:GOTMPDIR = Join-Path $previewCache 'go-tmp'
$env:TEMP = Join-Path $previewCache 'temp'
$env:TMP = $env:TEMP
New-Item -ItemType Directory -Force -Path $env:GOCACHE, $env:GOTMPDIR, $env:TEMP | Out-Null
$env:CANVAS_BACKEND_ADDR = '127.0.0.1:8080'
$env:CANVAS_BACKEND_DATA_DIR = Join-Path $previewRoot '.local/project-workbench-debug'
$env:CANVAS_DATABASE_DRIVER = 'sqlite'
$env:CANVAS_CORS_ORIGINS = 'http://localhost:3000,http://127.0.0.1:3000'
Remove-Item Env:DATABASE_URL, Env:REDIS_URL, Env:YINGCE_AGENT_URL -ErrorAction SilentlyContinue
Set-Location (Join-Path $previewRoot 'backend')
& $previewGoPath run ./cmd/server
exit $LASTEXITCODE
