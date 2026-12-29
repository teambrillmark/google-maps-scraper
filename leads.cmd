@echo off
rem Double-click, or type: leads, leads 50, leads send
setlocal
cd /d "%~dp0"
set DISABLE_TELEMETRY=1
set "OPTIONS=%*"
if /i "%~1"=="send" set "OPTIONS=-send-only"
echo(%~1|findstr /r "^[0-9][0-9]*$" >nul && set "OPTIONS=-leads %~1"
go build -o bin\leadsheet.exe .\cmd\leadsheet && bin\leadsheet.exe %OPTIONS%
set "RESULT=%errorlevel%"
rem Keep a double-clicked window open so the result can be read.
if "%~1"=="" pause
exit /b %RESULT%
