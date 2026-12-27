@echo off
setlocal DisableDelayedExpansion
set "ORBIT_PACKAGE=%~dp0orbit-desktop-companion"
cd /d "%SystemRoot%\System32" || exit /b 1
echo Orbit - Magpie local installation
echo This starts the bundled Windows app and installs the local plugin.
echo Check the ZIP source and SHA-256 before continuing. No hooks or MCP changes.
choice /c YN /n /m "Trust this package and install? [Y/N] "
if errorlevel 2 exit /b 1
if not errorlevel 1 exit /b 1
"%SystemRoot%\System32\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -Command ^
 "$ErrorActionPreference='Stop'; $dir=$env:ORBIT_PACKAGE; $exe=Join-Path $dir 'bin\orbit.exe';" ^
 "$cli=(Get-Command magpie.com -CommandType Application).Source;" ^
 "$expected=(Get-Content -LiteralPath (Join-Path $dir 'bin\sha256.txt') -Raw).Trim();" ^
 "if ((Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash -ne $expected) { throw 'Invalid Orbit checksum' };" ^
 "$app=Start-Process -FilePath $exe -ArgumentList 'serve','--no-browser' -WorkingDirectory $dir -WindowStyle Hidden -PassThru;" ^
 "Start-Sleep -Milliseconds 900; if ($app.HasExited -and $app.ExitCode -ne 0) { throw 'Orbit start failed' };" ^
 "& $cli plugin add --yes $dir; exit $LASTEXITCODE"
if errorlevel 1 (
  echo Installation failed. See orbit-desktop-companion\README.md.
  pause
  exit /b 1
)
echo Open Orbit in the Magpie sidebar. Keep this folder in place.
pause
