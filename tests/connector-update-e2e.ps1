param([string]$Go = 'go')
$ErrorActionPreference = 'Stop'
$project = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$dir = Join-Path $env:TEMP ('aqm-connector-' + [guid]::NewGuid().ToString('N'))
$hostName = 'local.ai_quota_monitor.test_' + $PID
$registry = @('Google\Chrome','Microsoft\Edge','Chromium') | ForEach-Object {
    'Registry::HKEY_CURRENT_USER\Software\' + $_ + '\NativeMessagingHosts\' + $hostName
}
if (@($registry | Where-Object { Test-Path -LiteralPath $_ }).Count) { throw 'Test host already exists' }
New-Item -ItemType Directory -Path $dir | Out-Null
# Compile the actual installer with a private host name and a simulated next release.
Copy-Item (Join-Path $project 'internal') $dir -Recurse
Copy-Item (Join-Path $project 'main.go'),(Join-Path $project 'go.mod') $dir
foreach ($file in @('internal/bridge/bridge.go','internal/bridge/extension/background.js')) {
    $path = Join-Path $dir $file
    [IO.File]::WriteAllText($path,[IO.File]::ReadAllText($path).Replace('local.ai_quota_monitor.gemini',$hostName))
}
$manifest = Join-Path $dir 'internal/bridge/extension/manifest.json'
$original = Get-Content -Raw $manifest | ConvertFrom-Json
$env:AQM_OLD_VERSION = $original.version
$original.version = $original.version + '.1'
$env:AQM_NEW_VERSION = $original.version
[IO.File]::WriteAllText($manifest,($original | ConvertTo-Json -Depth 8))
$env:AQM_EXE = Join-Path $dir 'selftest.exe'
Push-Location $dir
try {
    & $Go build -ldflags '-H=windowsgui' -o $env:AQM_EXE .
    if ($LASTEXITCODE) { throw 'Test build failed' }
} finally { Pop-Location }
$env:AQM_TEST_DIR = $dir
$env:AQM_PLAYWRIGHT = Join-Path $env:TEMP 'aqm-browser-check/node_modules/playwright-core'
$env:AQM_EDGE = Join-Path ${env:ProgramFiles(x86)} 'Microsoft/Edge/Application/msedge.exe'
try {
    node (Join-Path $PSScriptRoot 'connector-update-e2e.cjs')
    if ($LASTEXITCODE) { throw 'Connector update UI failed' }
} finally {
    $ownedManifest = Join-Path $dir 'local/ai-quota-monitor/gemini-bridge/native-host.json'
    foreach ($key in $registry) {
        if ((Test-Path -LiteralPath $key) -and (Get-Item -LiteralPath $key).GetValue('') -eq $ownedManifest) {
            Remove-Item -LiteralPath $key -Force
        }
    }
}
