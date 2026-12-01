#!/usr/bin/env bash
set -euo pipefail

mkdir -p dist

echo ">>> Running unit tests..."
go test ./...

echo ">>> Building Linux amd64 static binary (zero dependencies)..."
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/ai-quota-monitor-linux-amd64 .

echo ">>> Building Linux arm64 static binary (zero dependencies)..."
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o dist/ai-quota-monitor-linux-arm64 .

echo ">>> Building Windows 11 amd64 binary (zero dependencies, console)..."
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/ai-quota-monitor-windows-amd64.exe .

echo ">>> Building Windows 11 amd64 GUI binary (no black terminal window on double-click)..."
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w -H=windowsgui" -o dist/ai-quota-monitor-windows-amd64-gui.exe .

echo ">>> Done! Binaries in ./dist:"
ls -lh dist/
