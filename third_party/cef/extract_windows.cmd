@echo off
REM extract_windows.cmd — reensambla y extrae la distribucion CEF vendorizada
REM (third_party\cef\packages) en third_party\cef\windows64 con el layout
REM oficial (Release\, Resources\, include\, libcef_dll\, cmake\...). Uso
REM manual: mvforge ya lo hace automaticamente (pkg/cefvendor) al construir
REM con runtime=cef. Windows 10+ trae tar.exe (bsdtar) de serie.
setlocal enabledelayedexpansion
set HERE=%~dp0
set PKG=%HERE%packages
set OUT=%HERE%windows64
set TMP=%HERE%windows64.partial

set FOUND=0
for %%F in ("%PKG%\cef_binary_*_windows64_minimal.tar.bz2.part00") do call :extract "%%F"
if "%FOUND%"=="0" echo ERROR: no hay paquetes CEF windows64 en %PKG% & exit /b 1
echo CEF windows64 listo: %OUT%
exit /b 0

:extract
set P0=%~1
call set BASE=%%P0:.part00=%%
echo == %BASE% ==
if exist "%TMP%" rmdir /s /q "%TMP%"
mkdir "%TMP%"
copy /b "%BASE%.part00"+"%BASE%.part01"+"%BASE%.part02"+"%BASE%.part03"+"%BASE%.part04"+"%BASE%.part05" "%TMP%\bundle.tar.bz2" >nul
tar -xjf "%TMP%\bundle.tar.bz2" -C "%TMP%"
for /d %%D in ("%TMP%\cef_binary_*") do set TOP=%%D
if exist "%OUT%" rmdir /s /q "%OUT%"
move "%TOP%" "%OUT%" >nul
del "%TMP%\bundle.tar.bz2"
rmdir "%TMP%"
set FOUND=1
goto :eof
