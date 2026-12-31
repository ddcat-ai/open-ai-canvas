$ErrorActionPreference = "Stop"

$Version = if ($env:YINGPIX_BRIDGE_VERSION) { $env:YINGPIX_BRIDGE_VERSION } else { "2.1.0" }
$BaseUrl = if ($env:YINGPIX_BRIDGE_BASE_URL) { $env:YINGPIX_BRIDGE_BASE_URL.TrimEnd("/") } else { "https://cdn.yingpix.com/yingpix/releases/bridge-v$Version" }
$InstallDir = if ($env:YINGPIX_BRIDGE_INSTALL_DIR) { $env:YINGPIX_BRIDGE_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "YingpixBridge\bin" }

$Asset = "yingpix-bridge_${Version}_windows_amd64.exe"
$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("yingpix-bridge-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $TmpDir | Out-Null

try {
    $BinPath = Join-Path $TmpDir $Asset
    $SumsPath = Join-Path $TmpDir "SHA256SUMS"
    Write-Host "正在下载 $Asset 与 SHA256SUMS ..."
    Invoke-WebRequest -Uri "$BaseUrl/$Asset" -OutFile $BinPath
    Invoke-WebRequest -Uri "$BaseUrl/SHA256SUMS" -OutFile $SumsPath

    $Line = Get-Content $SumsPath | Where-Object { $_ -match "\s+\*?$([regex]::Escape($Asset))$" } | Select-Object -First 1
    if (-not $Line) { throw "SHA256SUMS 中未找到 $Asset" }
    $Expected = ($Line -split "\s+")[0].ToLowerInvariant()
    $Actual = (Get-FileHash -Algorithm SHA256 -Path $BinPath).Hash.ToLowerInvariant()
    if ($Expected -ne $Actual) { throw "SHA256 校验失败: expected=$Expected actual=$Actual" }

    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    $Target = Join-Path $InstallDir "yingpix-bridge.exe"
    Move-Item -Force -Path $BinPath -Destination $Target
    $ShimPath = Join-Path $InstallDir "yp.cmd"
    Set-Content -Path $ShimPath -Value "@echo off`r`n`"$Target`" %*`r`n" -Encoding Ascii
    Write-Host "安装完成: $Target (短别名: $ShimPath)"
    Write-Host "下一步: & `"$Target`" login --server https://canvas.yingpix.com"
} finally {
    Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $TmpDir
}
