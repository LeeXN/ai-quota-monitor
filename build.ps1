$ErrorActionPreference = "Stop"
New-Item -ItemType Directory -Force -Path dist | Out-Null

Write-Host ">>> Running unit tests..."
go test ./...

$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"

Write-Host ">>> Building Windows 11 CLI+Desktop binary..."
go build -trimpath -ldflags="-s -w" -o dist\ai-quota-monitor.exe .

Write-Host ">>> Building Windows 11 GUI-only binary (double-click without console window)..."
go build -trimpath -ldflags="-s -w -H=windowsgui" -o dist\ai-quota-monitor-gui.exe .

Write-Host ">>> Done! Output files in .\dist\"
Get-ChildItem dist\
