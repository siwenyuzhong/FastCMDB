@echo off

set AGENT_NAME=cmdb-agent
set INSTALL_DIR=%ProgramFiles%\cmdb-agent
set CONFIG_DIR=%ProgramData%\cmdb-agent

echo Uninstalling CMDB Agent...

sc stop %AGENT_NAME% 2>nul
sc delete %AGENT_NAME% 2>nul

if exist "%INSTALL_DIR%" rmdir /s /q "%INSTALL_DIR%"
if exist "%CONFIG_DIR%" rmdir /s /q "%CONFIG_DIR%"

echo CMDB Agent uninstalled successfully!
pause
