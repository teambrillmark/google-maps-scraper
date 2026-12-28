@echo off
rem Finds leads until 100 are complete, then asks whether to continue.
setlocal
cd /d "%~dp0"
set DISABLE_TELEMETRY=1
go build -o bin\leadsheet.exe .\cmd\leadsheet || exit /b 1
bin\leadsheet.exe %*
