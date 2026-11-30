@echo off
echo ===================================================
echo LocalFlow Installer Build System
echo ===================================================

echo.
echo [0/4] Compiling main LocalFlow application...
set PATH=%CD%\lib\dll;%PATH%
wails build

echo.
echo [1/4] Preparing payload directories...
if exist temp_payload rmdir /s /q temp_payload
mkdir temp_payload

echo.
echo [2/4] Copying files to payload...
copy "build\bin\LocalFlow.exe" "temp_payload\"
copy "lib\dll\*.dll" "temp_payload\"
mkdir "temp_payload\lib"
powershell -Command "Get-ChildItem -Path 'lib' -File | Copy-Item -Destination 'temp_payload\lib\'"
echo Copying browser companion extension to payload...
powershell -Command "Copy-Item -Path 'extension' -Destination 'temp_payload\extension' -Recurse"

echo [2.5/4] Copying GCC runtime DLL dependencies...
powershell -Command "$gcc = (Get-Command gcc -ErrorAction Stop).Source; $binDir = Split-Path $gcc; foreach ($dll in @('libstdc++-6.dll','libgcc_s_seh-1.dll','libwinpthread-1.dll','libgomp-1.dll')) { $p = Join-Path $binDir $dll; if (Test-Path $p) { Copy-Item $p 'temp_payload\' -Force; Copy-Item $p 'temp_payload\lib\' -Force } }"

echo.
echo Waiting for file locks to release...
powershell -Command "Start-Sleep -s 4"

echo.
echo [3/4] Zipping payload using PowerShell...
if exist "installer\payload.zip" del "installer\payload.zip"
powershell -Command "Compress-Archive -Path 'temp_payload\*' -DestinationPath 'installer\payload.zip' -Force"
rmdir /s /q temp_payload
echo Payload compressed successfully!

echo.
echo [4/4] Building Installer Wails app...
cd installer
wails build
cd ..

echo.
echo ===================================================
echo Build complete! Installer available at:
echo installer\build\bin\LocalFlowSetup.exe
echo ===================================================
