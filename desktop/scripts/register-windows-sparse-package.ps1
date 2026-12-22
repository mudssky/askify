<#
.SYNOPSIS
  为 Askify Windows 桌面端注册 / 卸载本地 Sparse Package 包身份，以启用官方 WinRT UserNotificationListener API。
  无需上架 Microsoft Store，且兼容 Askify 桌面端原地自更新（只要安装目录与可执行文件名不变，包身份持续有效）。

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File .\register-windows-sparse-package.ps1 -Action install
  powershell -ExecutionPolicy Bypass -File .\register-windows-sparse-package.ps1 -Action status
  powershell -ExecutionPolicy Bypass -File .\register-windows-sparse-package.ps1 -Action uninstall
#>
[CmdletBinding()]
param(
  [ValidateSet('install', 'uninstall', 'status')]
  [string]$Action = 'install',

  [string]$InstallDir = (Join-Path $env:LOCALAPPDATA 'Programs\Askify'),

  [string]$ExeName = ''
)

$ErrorActionPreference = 'Stop'
$PackageName = 'Mudssky.Askify'
$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$DesktopRoot = Split-Path -Parent $ScriptDir
$TemplateManifest = Join-Path $DesktopRoot 'build\windows\AppxManifest.xml'
$TemplateExeManifest = Join-Path $DesktopRoot 'build\windows\askify-desktop.exe.manifest'
$IconSource = Join-Path $DesktopRoot 'assets\appicon.png'

function Show-Status {
  $pkg = Get-AppxPackage -Name $PackageName -ErrorAction SilentlyContinue
  if ($null -eq $pkg) {
    Write-Host "[Askify] Sparse Package status: NOT REGISTERED" -ForegroundColor Yellow
    return
  }
  Write-Host "[Askify] Sparse Package status: REGISTERED" -ForegroundColor Green
  Write-Host "  PackageFullName : $($pkg.PackageFullName)"
  Write-Host "  InstallLocation : $($pkg.InstallLocation)"
  Write-Host "  Version         : $($pkg.Version)"
}

if ($Action -eq 'status') {
  Show-Status
  exit 0
}

if ($Action -eq 'uninstall') {
  $pkg = Get-AppxPackage -Name $PackageName -ErrorAction SilentlyContinue
  if ($null -ne $pkg) {
    Remove-AppxPackage -Package $pkg.PackageFullName
    Write-Host "[Askify] Removed Sparse Package: $($pkg.PackageFullName)" -ForegroundColor Green
  } else {
    Write-Host "[Askify] Sparse Package is not registered." -ForegroundColor Yellow
  }
  if (Test-Path $InstallDir) {
    Get-ChildItem -Path $InstallDir -Filter '*.exe.manifest' -ErrorAction SilentlyContinue | Remove-Item -Force
    $sparseDir = Join-Path $InstallDir 'sparse-pkg'
    if (Test-Path $sparseDir) {
      Remove-Item -Recurse -Force $sparseDir
    }
  }
  Write-Host "[Askify] Cleanup complete. Restart Askify Desktop to run unpackaged." -ForegroundColor Green
  exit 0
}

# Action = install
if (-not (Test-Path $InstallDir)) {
  throw "InstallDir not found: $InstallDir"
}

if ([string]::IsNullOrWhiteSpace($ExeName)) {
  foreach ($cand in @('askify-desktop.exe', 'askify-desktop-windows-amd64.exe', 'Askify.exe')) {
    if (Test-Path (Join-Path $InstallDir $cand)) {
      $ExeName = $cand
      break
    }
  }
}
if ([string]::IsNullOrWhiteSpace($ExeName) -or -not (Test-Path (Join-Path $InstallDir $ExeName))) {
  throw "Could not find Askify desktop executable under $InstallDir (pass -ExeName explicitly)."
}

$SparseDir = Join-Path $InstallDir 'sparse-pkg'
$AssetsDir = Join-Path $SparseDir 'assets'
New-Item -ItemType Directory -Force -Path $AssetsDir | Out-Null

if (Test-Path $IconSource) {
  Copy-Item -Force $IconSource (Join-Path $AssetsDir 'appicon.png')
}

$manifestContent = (Get-Content -Raw -Encoding UTF8 $TemplateManifest).Replace('__ASKIFY_EXE__', $ExeName)
$targetManifest = Join-Path $SparseDir 'AppxManifest.xml'
[System.IO.File]::WriteAllText($targetManifest, $manifestContent, [System.Text.UTF8Encoding]::new($false))

$targetExeManifest = Join-Path $InstallDir ($ExeName + '.manifest')
Copy-Item -Force $TemplateExeManifest $targetExeManifest

Write-Host "[Askify] Registering Sparse Package for $InstallDir\$ExeName ..."
Add-AppxPackage -Register $targetManifest -ExternalLocation $InstallDir -ForceApplicationShutdown

Show-Status
Write-Host ""
Write-Host "下一步：重启 Askify 桌面端，在「设置 → 桌面端 → Windows 系统通知接管」点击「申请通知访问权限」即可启用。" -ForegroundColor Cyan
