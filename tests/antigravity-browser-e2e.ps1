param([Parameter(Mandatory=$true)][string]$GuiExecutable,[Parameter(Mandatory=$true)][string]$CliExecutable)
$ErrorActionPreference = 'Stop'
$hostName = 'local.ai_quota_monitor.agy_test_' + $PID
$registryPath = 'Registry::HKEY_CURRENT_USER\Software\Microsoft\Edge\NativeMessagingHosts\' + $hostName
if (Test-Path -LiteralPath $registryPath) { throw 'Test native host already exists' }
$root = Join-Path $env:TEMP ('aqm-agy-browser-' + $PID)
$extension = Join-Path $root 'extension'
New-Item -ItemType Directory -Force -Path $extension | Out-Null
Copy-Item (Join-Path $PSScriptRoot '..\internal\bridge\extension\*') $extension -Recurse
$background = Join-Path $extension 'background.js'
$source = [IO.File]::ReadAllText($background).Replace('local.ai_quota_monitor.gemini',$hostName)
[IO.File]::WriteAllText($background,$source,[Text.UTF8Encoding]::new($false))
$extensionManifest = Join-Path $extension 'manifest.json'
$manifestData = Get-Content -LiteralPath $extensionManifest -Raw | ConvertFrom-Json
$manifestData.host_permissions = @($manifestData.host_permissions) + @($manifestData.optional_host_permissions)
$manifestData.PSObject.Properties.Remove('optional_host_permissions')
[IO.File]::WriteAllText($extensionManifest,($manifestData | ConvertTo-Json -Depth 12),[Text.UTF8Encoding]::new($false))
$hostManifest = Join-Path $root 'native-host.json'
$manifest = @{name=$hostName; description='Temporary test host'; path=$GuiExecutable; type='stdio'; allowed_origins=@('chrome-extension://gfajbkpabipcjlppmhakedfgbnkggkgf/')}
[IO.File]::WriteAllText($hostManifest,($manifest | ConvertTo-Json -Depth 5),[Text.UTF8Encoding]::new($false))
try {
    New-Item -Path $registryPath -Force | Out-Null
    Set-Item -LiteralPath $registryPath -Value $hostManifest
    $env:AQM_TEST_DIR=$root
    $env:AQM_EXTENSION=$extension
    $env:AQM_EXE=$CliExecutable
    $env:AQM_PLAYWRIGHT=Join-Path $env:TEMP 'aqm-browser-check\node_modules\playwright-core'
    $env:AQM_EDGE=Join-Path ${env:ProgramFiles(x86)} 'Microsoft\Edge\Application\msedge.exe'
    node (Join-Path $PSScriptRoot 'antigravity-browser-e2e.cjs')
    if ($LASTEXITCODE -ne 0) { throw 'Antigravity browser check failed' }
} finally {
    if ((Test-Path -LiteralPath $registryPath) -and (Get-Item -LiteralPath $registryPath).GetValue('') -eq $hostManifest) { Remove-Item -LiteralPath $registryPath -Force }
}
