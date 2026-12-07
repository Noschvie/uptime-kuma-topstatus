@echo off
REM scripts/download-libs.cmd
REM Downloads external JavaScript libraries for local hosting
REM Usage: scripts\download-libs.cmd

setlocal EnableDelayedExpansion

set "STATIC_DIR=frontend\static\js"

echo ====================================
echo  JavaScript Library Downloader
echo ====================================
echo.

REM Erstelle Verzeichnis falls nicht vorhanden
if not exist "%STATIC_DIR%" (
    echo Creating directory: %STATIC_DIR%
    mkdir "%STATIC_DIR%"
)

REM Prüfe ob curl verfügbar ist (Windows 10+)
where curl >nul 2>nul
if %errorlevel% neq 0 (
    echo ERROR: curl is not available on this system
    echo Please install curl or use download-libs.py instead
    exit /b 1
)

REM Socket.io — Version an Server anpassen (package.json: socket.io@4.8.3)
echo Downloading Socket.io 4.8.3...
curl -L -f -o "%STATIC_DIR%\socket.io.min.js" "https://cdn.socket.io/4.8.3/socket.io.min.js"
if %errorlevel% equ 0 (
    echo [OK] Socket.io downloaded successfully
) else (
    echo [ERROR] Failed to download Socket.io
    exit /b 1
)

echo.
echo ====================================
echo  All downloads completed!
echo ====================================
echo.
echo Files downloaded to: %STATIC_DIR%
dir "%STATIC_DIR%\*.js" 2>nul
echo.
echo Next steps:
echo    1. Reference the downloaded libraries in your HTML
echo       ^<script src="/static/js/socket.io.min.js"^>^</script^>
echo    2. Rebuild your Docker image if needed
echo.

endlocal
