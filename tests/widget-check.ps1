param([Parameter(Mandatory=$true)][string]$Executable, [string]$PreviewDir)
$ErrorActionPreference = 'Stop'
Add-Type -TypeDefinition @'
using System;
using System.Text;
using System.Runtime.InteropServices;
public static class WidgetTestWin32 {
    [StructLayout(LayoutKind.Sequential)] public struct RECT { public int Left, Top, Right, Bottom; }
    [DllImport("user32.dll")] public static extern bool PrintWindow(IntPtr window, IntPtr dc, uint flags);
    [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, uint msg, IntPtr wp, IntPtr lp);
    [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool GetLayeredWindowAttributes(IntPtr h, out uint colorKey, out byte alpha, out uint flags);
    [DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr h, IntPtr after, int x, int y, int cx, int cy, uint flags);
    [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern int GetClassName(IntPtr h, StringBuilder s, int size);
    public delegate bool EnumProc(IntPtr h, IntPtr l);
    [DllImport("user32.dll")] public static extern bool EnumWindows(EnumProc cb, IntPtr l);
    public static IntPtr FindMenu(uint pid) {
        IntPtr found = IntPtr.Zero;
        EnumWindows((h, l) => { uint id; GetWindowThreadProcessId(h, out id); var name = new StringBuilder(32); GetClassName(h, name, name.Capacity); if (id == pid && name.ToString() == "#32768" && IsWindowVisible(h)) found = h; return true; }, IntPtr.Zero);
        return found;
    }
}
'@
function Save-WidgetPreview($handle, [string]$skin) {
    if (!$PreviewDir) { return }
    Add-Type -AssemblyName System.Drawing
    $r = New-Object WidgetTestWin32+RECT
    [WidgetTestWin32]::GetWindowRect($handle, [ref]$r) | Out-Null
    $image = [Drawing.Bitmap]::new(($r.Right-$r.Left), ($r.Bottom-$r.Top))
    $graphics = [Drawing.Graphics]::FromImage($image)
    $dc = $graphics.GetHdc()
    try {
        if (![WidgetTestWin32]::PrintWindow($handle, $dc, 2)) { throw 'Cannot capture test widget' }
    } finally { $graphics.ReleaseHdc($dc); $graphics.Dispose() }
    try { $image.Save((Join-Path $PreviewDir ("widget-" + $skin + ".png")), [Drawing.Imaging.ImageFormat]::Png) }
    finally { $image.Dispose() }
}
$dir = Join-Path $env:TEMP ('aqm-widget-check-' + $PID)
New-Item -ItemType Directory -Force -Path $dir | Out-Null
$config = Join-Path $dir 'config.jsonc'
Copy-Item (Join-Path $PSScriptRoot '..\config.example.jsonc') $config
$p = Start-Process -FilePath $Executable -ArgumentList @('--demo','--config',$config,'--listen','127.0.0.1:0') -WindowStyle Hidden -PassThru
try {
    $handle = [IntPtr]::Zero
    for ($i = 0; $i -lt 100; $i++) {
        Start-Sleep -Milliseconds 100
        $p.Refresh(); $handle = $p.MainWindowHandle
        if ($handle -ne [IntPtr]::Zero) { break }
    }
    if ($handle -eq [IntPtr]::Zero) { throw 'Widget window did not open' }
    Start-Sleep -Milliseconds 1200
    Save-WidgetPreview $handle dark
    $settings = $config + '.widget.json'
    [WidgetTestWin32]::PostMessage($handle, 0x0202, [IntPtr]::Zero, [IntPtr]::new((48 -shl 16) -bor 300)) | Out-Null
    $accountMenu = [IntPtr]::Zero
    for ($i = 0; $i -lt 30; $i++) { Start-Sleep -Milliseconds 100; $accountMenu = [WidgetTestWin32]::FindMenu($p.Id); if ($accountMenu -ne [IntPtr]::Zero) { break } }
    if ($accountMenu -eq [IntPtr]::Zero) { throw 'Account selection menu did not open' }
    foreach ($key in @(40,40,13)) { [WidgetTestWin32]::PostMessage($accountMenu, 0x0100, [IntPtr]::new($key), [IntPtr]::Zero) | Out-Null; Start-Sleep -Milliseconds 80 }
    Start-Sleep -Milliseconds 150
    $after = Get-Content $settings -Raw | ConvertFrom-Json
    if ($after.accounts.'google-gemini' -ne 'google-gemini-work') { throw 'Selecting the second Gemini account failed' }
    [WidgetTestWin32]::PostMessage($handle, 0x0202, [IntPtr]::Zero, [IntPtr]::new((15 -shl 16) -bor 312)) | Out-Null
    Start-Sleep -Milliseconds 150
    if ([WidgetTestWin32]::IsWindowVisible($handle)) { throw 'Hide button did not hide widget' }
    [WidgetTestWin32]::PostMessage($handle, 0x8002, [IntPtr]::new(1), [IntPtr]::new(0x0203)) | Out-Null
    Start-Sleep -Milliseconds 150
    if (![WidgetTestWin32]::IsWindowVisible($handle)) { throw 'Tray double-click did not restore widget' }
    $rect = New-Object WidgetTestWin32+RECT
    [WidgetTestWin32]::GetWindowRect($handle, [ref]$rect) | Out-Null
    [WidgetTestWin32]::SetWindowPos($handle, [IntPtr]::Zero, ($rect.Left + 5), ($rect.Top + 5), 0, 0, 0x0015) | Out-Null
    [WidgetTestWin32]::PostMessage($handle, 0x0232, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
    Start-Sleep -Milliseconds 150
    $afterMove = Get-Content $settings -Raw | ConvertFrom-Json
    if (!$afterMove.positioned -or $afterMove.hidden) { throw 'Widget position or visibility was not saved' }
    [WidgetTestWin32]::PostMessage($handle, 0x0205, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
    $menu = [IntPtr]::Zero
    for ($i = 0; $i -lt 30; $i++) { Start-Sleep -Milliseconds 100; $menu = [WidgetTestWin32]::FindMenu($p.Id); if ($menu -ne [IntPtr]::Zero) { break } }
    if ($menu -eq [IntPtr]::Zero) { throw 'Widget context menu did not open' }
    foreach ($key in @(40,40,40,40,39,40,13)) {
        [WidgetTestWin32]::PostMessage($menu, 0x0100, [IntPtr]::new($key), [IntPtr]::Zero) | Out-Null
        Start-Sleep -Milliseconds 80
    }
    Start-Sleep -Milliseconds 250
    $opacity = Get-Content $settings -Raw | ConvertFrom-Json
    if ($opacity.opacity -ne 60) { throw "Opacity menu did not save 60 percent: $($opacity.opacity)" }
    [uint32]$colorKey = 0; [byte]$alpha = 0; [uint32]$flags = 0
    if (![WidgetTestWin32]::GetLayeredWindowAttributes($handle, [ref]$colorKey, [ref]$alpha, [ref]$flags) -or $alpha -ne 153) { throw "Windows opacity was not applied: $alpha" }
    [WidgetTestWin32]::PostMessage($handle, 0x0205, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null
    for ($i = 0; $i -lt 30; $i++) { Start-Sleep -Milliseconds 100; $menu = [WidgetTestWin32]::FindMenu($p.Id); if ($menu -ne [IntPtr]::Zero) { break } }
    if ($menu -eq [IntPtr]::Zero) { throw 'Appearance menu did not open' }
    foreach ($key in @(40,40,40,40,40,13)) {
        [WidgetTestWin32]::PostMessage($menu, 0x0100, [IntPtr]::new($key), [IntPtr]::Zero) | Out-Null
        Start-Sleep -Milliseconds 80
    }
    $light = Get-Content $settings -Raw | ConvertFrom-Json
    if (!$light.light -or $light.opacity -ne 60) {throw 'Light appearance or opacity was lost'}
    Save-WidgetPreview $handle light
    Write-Output 'Windows widget: source overview, account selection, hide, tray restore, opacity, and position persistence passed'
} finally {
    if (Get-Process -Id $p.Id -ErrorAction SilentlyContinue) { Stop-Process -Id $p.Id }
}
