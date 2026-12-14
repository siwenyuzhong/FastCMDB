@echo off
setlocal enabledelayedexpansion

set AGENT_NAME=cmdb-agent
set INSTALL_DIR=%ProgramFiles%\cmdb-agent
set CONFIG_DIR=%ProgramData%\cmdb-agent

echo Installing CMDB Agent...

if not exist "%INSTALL_DIR%" mkdir "%INSTALL_DIR%"
if not exist "%CONFIG_DIR%" mkdir "%CONFIG_DIR%"
if not exist "%INSTALL_DIR%\logs" mkdir "%INSTALL_DIR%\logs"
if not exist "%INSTALL_DIR%\configs" mkdir "%INSTALL_DIR%\configs"
if not exist "%INSTALL_DIR%\data" mkdir "%INSTALL_DIR%\data"

copy /Y "%~dp0cmdb-agent.exe" "%INSTALL_DIR%\"

REM 分发配置模板 / 字段定义 / 采集脚本与示例（若存在），避免用户不知道如何配置
if exist "%~dp0configs\agent.yaml" copy /Y "%~dp0configs\agent.yaml" "%CONFIG_DIR%\"
if exist "%~dp0configs\agent.yaml" copy /Y "%~dp0configs\agent.yaml" "%INSTALL_DIR%\configs\"
if exist "%~dp0configs\fields.json" copy /Y "%~dp0configs\fields.json" "%INSTALL_DIR%\configs\"
if exist "%~dp0scripts" xcopy /E /I /Y "%~dp0scripts" "%INSTALL_DIR%\scripts\"

echo Creating Windows Service...
sc create %AGENT_NAME% binPath= "%INSTALL_DIR%\cmdb-agent.exe -config %CONFIG_DIR%\agent.yaml" start= auto DisplayName= "CMDB Agent"
sc description %AGENT_NAME% "CMDB Agent for configuration management"
sc start %AGENT_NAME%

echo CMDB Agent installed successfully!
echo Service: %AGENT_NAME%
echo Config: %CONFIG_DIR%\agent.yaml
pause
