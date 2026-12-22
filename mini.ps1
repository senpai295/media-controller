[CmdletBinding()]
param(
  [string]$Url = "http://localhost:18272/ui/popup.html",
  [int]$Width = 340,
  [int]$Height = 260,
  [string]$TitleMatch = "Media Controller",
  [switch]$NoBackend,
  [switch]$Stop,
  [switch]$StopBackend,
  [switch]$WaitForExit
)

$ErrorActionPreference = "Stop"

Add-Type @"
using System;
using System.Runtime.InteropServices;
using System.Text;

public class WinTop {
  public delegate bool EnumWindowsProc(IntPtr hWnd, IntPtr lParam);

  [DllImport("user32.dll")] static extern bool EnumWindows(EnumWindowsProc lpEnumFunc, IntPtr lParam);
  [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr hWnd);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetWindowText(IntPtr hWnd, StringBuilder lpString, int nMaxCount);
  [DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr hWnd, IntPtr hWndInsertAfter, int X, int Y, int cx, int cy, uint uFlags);
  [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr hWnd, uint Msg, IntPtr wParam, IntPtr lParam);

  public static readonly IntPtr HWND_TOPMOST = new IntPtr(-1);
  public static readonly IntPtr HWND_NOTOPMOST = new IntPtr(-2);
  public const uint SWP_NOMOVE = 0x0002;
  public const uint SWP_NOSIZE = 0x0001;
  public const uint SWP_NOACTIVATE = 0x0010;
  public const uint WM_CLOSE = 0x0010;

  public static IntPtr FindWidgetWindow(string titleContains) {
    IntPtr found = IntPtr.Zero;
    EnumWindows((hWnd, _) => {
      if (!IsWindowVisible(hWnd)) return true;
      var sb = new StringBuilder(256);
      GetWindowText(hWnd, sb, sb.Capacity);
      if (sb.ToString().IndexOf(titleContains, StringComparison.OrdinalIgnoreCase) >= 0) {
        found = hWnd;
        return false;
      }
      return true;
    }, IntPtr.Zero);
    return found;
  }
}
"@

function Find-BackendExe {
  $candidates = @(
    (Join-Path $PSScriptRoot "media-controller-gui.exe"),
    (Join-Path $PSScriptRoot "media-controller.exe"),
    (Join-Path $PSScriptRoot "dist\media-controller-gui.exe"),
    (Join-Path $PSScriptRoot "dist\media-controller.exe")
  )
  return $candidates | Where-Object { Test-Path $_ } | Select-Object -First 1
}

function Find-BrowserExe {
  $candidates = @(
    "$env:ProgramFiles\Google\Chrome\Application\chrome.exe",
    "${env:ProgramFiles(x86)}\Google\Chrome\Application\chrome.exe",
    "$env:ProgramFiles\Microsoft\Edge\Application\msedge.exe",
    "${env:ProgramFiles(x86)}\Microsoft\Edge\Application\msedge.exe"
  )
  return $candidates | Where-Object { Test-Path $_ } | Select-Object -First 1
}

if ($Stop) {
  $hwnd = [WinTop]::FindWidgetWindow($TitleMatch)
  if ($hwnd -ne [IntPtr]::Zero) {
    [void][WinTop]::PostMessage($hwnd, [WinTop]::WM_CLOSE, [IntPtr]::Zero, [IntPtr]::Zero)
  }
  if ($StopBackend) {
    Get-Process -Name "media-controller", "media-controller-gui" -ErrorAction SilentlyContinue | Stop-Process -Force
  }
  exit 0
}

if (-not $NoBackend) {
  $existing = Get-Process -Name "media-controller", "media-controller-gui" -ErrorAction SilentlyContinue
  if (-not $existing) {
    $backend = Find-BackendExe
    if ($backend) {
      Start-Process -FilePath $backend -WorkingDirectory (Split-Path -Parent $backend) -WindowStyle Hidden
      Start-Sleep -Milliseconds 600
    } else {
      Write-Warning "No local media-controller(.exe) found next to mini.ps1; assuming backend is already running or remote."
    }
  }
}

$browser = Find-BrowserExe
if (-not $browser) {
  throw "Google Chrome or Microsoft Edge was not found."
}

$tempProfile = $false
if ($WaitForExit) {
  $ProfileDir = Join-Path $env:TEMP ("MediaWidget-" + [guid]::NewGuid().ToString("N"))
  $tempProfile = $true
} else {
  $ProfileDir = Join-Path $env:LOCALAPPDATA "MediaWidgetProfile"
}

New-Item -ItemType Directory -Path $ProfileDir -Force | Out-Null

$browserArgs = @(
  "--app=$Url",
  "--window-size=$Width,$Height",
  "--user-data-dir=$ProfileDir",
  "--no-first-run",
  "--disable-features=TranslateUI"
)

$proc = Start-Process -FilePath $browser -ArgumentList $browserArgs -PassThru

$hwnd = [IntPtr]::Zero
for ($i = 0; $i -lt 40; $i++) {
  $hwnd = [WinTop]::FindWidgetWindow($TitleMatch)
  if ($hwnd -ne [IntPtr]::Zero) { break }
  Start-Sleep -Milliseconds 250
}

if ($hwnd -ne [IntPtr]::Zero) {
  [void][WinTop]::SetWindowPos(
    $hwnd,
    [WinTop]::HWND_TOPMOST,
    0, 0, 0, 0,
    [WinTop]::SWP_NOMOVE -bor [WinTop]::SWP_NOSIZE -bor [WinTop]::SWP_NOACTIVATE
  )
} else {
  Write-Warning "Widget window matching '$TitleMatch' did not appear in time (PID $($proc.Id))."
}

if ($WaitForExit -and $proc) {
  try {
    $proc.WaitForExit()
  } finally {
    if ($tempProfile -and (Test-Path $ProfileDir)) {
      Remove-Item -Path $ProfileDir -Recurse -Force -ErrorAction SilentlyContinue
    }
  }
}