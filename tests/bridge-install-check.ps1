param([Parameter(Mandatory=$true)][string]$Executable)
$ErrorActionPreference = 'Stop'
$hosts = @('Google\Chrome','Microsoft\Edge','Chromium') | ForEach-Object {
    'Registry::HKEY_CURRENT_USER\Software\' + $_ + '\NativeMessagingHosts\local.ai_quota_monitor.gemini'
}
foreach ($hostPath in $hosts) { if (Test-Path -LiteralPath $hostPath) { throw 'Existing native-host registration found; refusing to replace it during tests.' } }
$dir = Join-Path $env:TEMP ('aqm-bridge-install-' + $PID)
New-Item -ItemType Directory -Force -Path $dir | Out-Null
$config = Join-Path $dir 'config.jsonc'
Copy-Item (Join-Path $PSScriptRoot '..\config.example.jsonc') $config
$listener = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::Loopback,0)
$listener.Start(); $port = $listener.LocalEndpoint.Port; $listener.Stop()
$oldLocal = $env:LOCALAPPDATA
$env:LOCALAPPDATA = Join-Path $dir 'local'
$p = $null
try {
    $p = Start-Process -FilePath $Executable -ArgumentList @('--demo','--no-browser','--config',$config,'--listen',"127.0.0.1:$port") -WindowStyle Hidden -PassThru
    $response = $null
    for ($i = 0; $i -lt 60; $i++) {
        try { $response = Invoke-RestMethod -Method Post -Uri "http://127.0.0.1:$port/api/bridge" -ContentType 'application/json' -Body '{}'; break }
        catch { Start-Sleep -Milliseconds 100 }
    }
    if (!$response -or !(Test-Path (Join-Path $response.path 'manifest.json'))) { throw 'Connector installation did not return a usable directory' }
    $manifest = Join-Path (Split-Path $response.path) 'native-host.json'
    foreach ($hostPath in $hosts) {
        if (!(Test-Path -LiteralPath $hostPath) -or (Get-Item -LiteralPath $hostPath).GetValue('') -ne $manifest) { throw "Native host registration did not match $hostPath" }
    }
    Write-Output 'Gemini connector: staging and per-user Chrome/Edge native-host registration passed'
} finally {
    if ($p -and (Get-Process -Id $p.Id -ErrorAction SilentlyContinue)) { Stop-Process -Id $p.Id }
    $env:LOCALAPPDATA = $oldLocal
    if ($manifest) {
        foreach ($hostPath in $hosts) {
            if ((Test-Path -LiteralPath $hostPath) -and (Get-Item -LiteralPath $hostPath).GetValue('') -eq $manifest) { Remove-Item -LiteralPath $hostPath -Force }
        }
    }
}
