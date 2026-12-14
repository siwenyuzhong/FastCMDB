import React from 'react';
import {useNavigate} from 'react-router-dom';
import {useTheme} from '../ThemeContext';
import {useAuth} from '../AuthContext';
import AppSidebar from '../components/AppSidebar';
import NoPermissionPage from '../components/NoPermissionPage';

const styles = {
    page: {flex: 1, overflow: 'auto', padding: '0 12px 24px 12px'},
    title: {fontSize: 20, fontWeight: 700, marginBottom: 4},
    subtitle: {fontSize: 13, color: 'var(--text-2)', marginBottom: 24},
    section: {background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 10, padding: 20, marginBottom: 20},
    h2: {fontSize: 16, fontWeight: 600, marginBottom: 12, display: 'flex', alignItems: 'center', gap: 8},
    p: {fontSize: 13, color: 'var(--text-2)', lineHeight: 1.8, marginBottom: 12},
    code: {background: 'var(--surface-2)', padding: '1px 5px', borderRadius: 3, fontFamily: 'monospace', fontSize: 12, color: 'var(--accent)'},
    pre: {background: 'var(--surface-2)', border: '1px solid var(--border)', borderRadius: 6, padding: 12, fontSize: 12, fontFamily: 'monospace', lineHeight: 1.6, overflow: 'auto', marginBottom: 12},
    table: {width: '100%', borderCollapse: 'collapse', fontSize: 13, marginBottom: 12},
    th: {textAlign: 'left', padding: '8px 10px', borderBottom: '1px solid var(--border)', color: 'var(--text-2)', fontWeight: 600, fontSize: 12},
    td: {padding: '8px 10px', borderBottom: '1px solid var(--border)', color: 'var(--text)', fontSize: 12, fontFamily: 'monospace'},
    tdLabel: {padding: '8px 10px', borderBottom: '1px solid var(--border)', color: 'var(--text)'},
    li: {fontSize: 13, color: 'var(--text-2)', lineHeight: 2},
};

export default function AgentDataReport() {
    const {theme, toggleTheme} = useTheme();
    const {user, logout} = useAuth();
    const navigate = useNavigate();

    if (!user) return null;

    return (
        <div className="app-shell app-shell-page">
            <AppSidebar
                title="Agent管理"
                subtitle="Agent 数据上报说明"
                brandIcon="bi bi-hdd-network"
                theme={theme}
                onToggleTheme={toggleTheme}
                username={user?.username}
                onLogout={logout}
            />
            <div className="app-content" style={{padding: '46px 12px 0 12px', overflow: 'hidden', marginLeft: 6, background: 'var(--surface)', border: '1px solid var(--border-2)', borderRadius: 12, display: 'flex', flexDirection: 'column', height: 'calc(100vh - 24px)'}}>
                <div style={styles.page}>
                    {/* 返回按钮 */}
                    <div style={{display: 'flex', gap: 8, marginBottom: 16}}>
                        <button
                            onClick={() => navigate('/agent-management')}
                            style={{padding: '8px 16px', background: 'transparent', color: 'var(--text-2)', border: '1px solid var(--border)', borderRadius: 6, cursor: 'pointer', fontSize: 13}}
                        >
                            <i className="bi bi-arrow-left" style={{marginRight: 6}}/>返回 Agent 管理
                        </button>
                    </div>

                    <h1 style={styles.title}>数据上报说明</h1>
                    <p style={styles.subtitle}>了解如何自定义 Agent 采集字段以及自动更新机房管理中的设备字段</p>

                    {/* 概述 */}
                    <div style={styles.section}>
                        <h2 style={styles.h2}><i className="bi bi-info-circle" style={{color: 'var(--accent)'}}/> 概述</h2>
                        <p style={styles.p}>
                            Agent 支持通过内置指标采集和自定义脚本来上报数据。上报的数据分为两类：
                        </p>
                        <ul style={{margin: '0 0 12px', paddingLeft: 20}}>
                            <li style={styles.li}><strong>内置指标</strong>：CPU、内存、磁盘、网络等系统指标，由 Agent 自动采集上报</li>
                            <li style={styles.li}><strong>自定义脚本</strong>：用户编写 Python/Shell/PowerShell/Batch 脚本，Agent 定时执行并将输出作为数据上报</li>
                        </ul>
                        <p style={styles.p}>
                            当 Agent 绑定了设备（在机房管理编辑弹窗中关联 Agent），上报数据中与设备字段名匹配的字段会自动写入设备表。
                        </p>
                    </div>

                    {/* 字段映射 */}
                    <div style={styles.section}>
                        <h2 style={styles.h2}><i className="bi bi-list-columns" style={{color: 'var(--accent)'}}/> 自动字段映射</h2>
                        <p style={styles.p}>
                            Agent 上报的数据中，以下字段名会自动更新到机房管理对应设备的字段中：
                        </p>
                        <table style={styles.table}>
                            <thead>
                                <tr>
                                    <th style={styles.th}>字段名</th>
                                    <th style={styles.th}>映射到设备列</th>
                                    <th style={styles.th}>说明</th>
                                </tr>
                            </thead>
                            <tbody>
                                <tr><td style={styles.td}>name</td><td style={styles.tdLabel}>名称</td><td style={styles.tdLabel}>设备名称</td></tr>
                                <tr><td style={styles.td}>server_type</td><td style={styles.tdLabel}>设备类型</td><td style={styles.tdLabel}>物理机/虚拟机</td></tr>
                                <tr><td style={styles.td}>region</td><td style={styles.tdLabel}>区域</td><td style={styles.tdLabel}></td></tr>
                                <tr><td style={styles.td}>environment</td><td style={styles.tdLabel}>环境</td><td style={styles.tdLabel}>生产/测试/开发</td></tr>
                                <tr><td style={styles.td}>status</td><td style={styles.tdLabel}>状态</td><td style={styles.tdLabel}>在线/离线</td></tr>
                                <tr><td style={styles.td}>management_ip</td><td style={styles.tdLabel}>管理IP</td><td style={styles.tdLabel}></td></tr>
                                <tr><td style={styles.td}>out_of_band_ip</td><td style={styles.tdLabel}>带外IP</td><td style={styles.tdLabel}></td></tr>
                                <tr><td style={styles.td}>brand</td><td style={styles.tdLabel}>品牌</td><td style={styles.tdLabel}>厂商名称</td></tr>
                                <tr><td style={styles.td}>server_model</td><td style={styles.tdLabel}>设备型号</td><td style={styles.tdLabel}></td></tr>
                                <tr><td style={styles.td}>device_category</td><td style={styles.tdLabel}>设备大类</td><td style={styles.tdLabel}>服务器/网络设备/存储</td></tr>
                                <tr><td style={styles.td}>specification</td><td style={styles.tdLabel}>规格</td><td style={styles.tdLabel}></td></tr>
                                <tr><td style={styles.td}>responsible_person</td><td style={styles.tdLabel}>负责人</td><td style={styles.tdLabel}></td></tr>
                                <tr><td style={styles.td}>supplier</td><td style={styles.tdLabel}>供应商</td><td style={styles.tdLabel}></td></tr>
                                <tr><td style={styles.td}>source</td><td style={styles.tdLabel}>来源</td><td style={styles.tdLabel}>采购/租赁/迁移</td></tr>
                                <tr><td style={styles.td}>os_version</td><td style={styles.tdLabel}>系统版本</td><td style={styles.tdLabel}></td></tr>
                                <tr><td style={styles.td}>serial_number</td><td style={styles.tdLabel}>序列号</td><td style={styles.tdLabel}></td></tr>
                                <tr><td style={styles.td}>asset_number</td><td style={styles.tdLabel}>资产编号</td><td style={styles.tdLabel}></td></tr>
                                <tr><td style={styles.td}>cpu_name</td><td style={styles.tdLabel}>CPU名称</td><td style={styles.tdLabel}></td></tr>
                                <tr><td style={styles.td}>cpu_model</td><td style={styles.tdLabel}>CPU型号</td><td style={styles.tdLabel}></td></tr>
                                <tr><td style={styles.td}>cpu_frequency</td><td style={styles.tdLabel}>CPU频率</td><td style={styles.tdLabel}></td></tr>
                                <tr><td style={styles.td}>physical_cores</td><td style={styles.tdLabel}>物理核心数</td><td style={styles.tdLabel}></td></tr>
                                <tr><td style={styles.td}>logical_cores</td><td style={styles.tdLabel}>逻辑核心数</td><td style={styles.tdLabel}></td></tr>
                                <tr><td style={styles.td}>memory_size_gb</td><td style={styles.tdLabel}>内存大小(GB)</td><td style={styles.tdLabel}>单位: GB</td></tr>
                            </tbody>
                        </table>
                        <p style={styles.p}>
                            当 Agent 上报数据的 key 与上表字段名匹配时，对应的设备字段会自动更新。Agent 脚本输出会自动添加 <code style={styles.code}>script_</code> 前缀，后端在匹配时会自动去除前缀。
                        </p>
                    </div>

                    {/* 自定义采集脚本 */}
                    <div style={styles.section}>
                        <h2 style={styles.h2}><i className="bi bi-file-earmark-code" style={{color: 'var(--accent)'}}/> 编写自定义采集脚本</h2>
                        <p style={styles.p}>
                            在 Agent 配置文件的 <code style={styles.code}>scripts</code> 段中添加自定义脚本定义：
                        </p>
                        <pre style={styles.pre}>{`scripts:
  - name: memory_size_gb
    path: collect_mem.py
    type: python
    timeout: 10
  - name: disk_info
    path: collect_disk.sh
    type: shell
    timeout: 10
  - name: win_io
    path: collect_win_io.ps1
    type: powershell
    timeout: 30
    env:
      REGION: cn-east
  - name: win_disk
    path: collect_win_disk.bat
    type: bat
    timeout: 30
    env:
      DISK: C`}</pre>
                        <p style={styles.p}>
                            脚本需要输出 JSON 格式到 stdout，支持 Python、Shell、PowerShell、Batch 四种类型：
                        </p>
                        <p style={{...styles.p, fontWeight: 600, marginBottom: 4}}>Python 示例 (<code style={styles.code}>collect_mem.py</code>)</p>
                        <pre style={styles.pre}>{`import psutil
import json

mem = psutil.virtual_memory()
print(json.dumps({
    "memory_size_gb": round(mem.total / (1024**3), 2),
    "memory_usage_percent": mem.percent
}))`}</pre>
                        <p style={{...styles.p, fontWeight: 600, marginBottom: 4}}>Shell 示例 (<code style={styles.code}>collect_disk.sh</code>)</p>
                        <pre style={styles.pre}>{`#!/bin/bash
# 采集磁盘信息
disk_total=$(df -B1 / | awk 'NR==2{print $2}')
disk_used=$(df -B1 / | awk 'NR==2{print $3}')
disk_free=$(df -B1 / | awk 'NR==2{print $4}')
disk_usage=$(df -h / | awk 'NR==2{print $5}' | tr -d '%')

cat <<EOF
{"disk_total": $disk_total, "disk_used": $disk_used, "disk_free": $disk_free, "disk_usage_percent": $disk_usage}
EOF`}</pre>
                        <p style={styles.p}>
                            脚本文件放在 Agent 的 <code style={styles.code}>scripts/</code> 目录下。Agent 会根据配置定期执行脚本，并将输出上报到服务端。
                        </p>
                        <p style={styles.p}>
                            <strong>注意：</strong> 脚本执行超时会终止（由 <code style={styles.code}>timeout</code> 控制），建议保持脚本轻量快速。
                        </p>
                    </div>

                    {/* Windows 类型脚本上报范例 */}
                    <div style={styles.section}>
                        <h2 style={styles.h2}><i className="bi bi-windows" style={{color: 'var(--accent)'}}/> Windows 类型脚本自定义参数上报范例</h2>
                        <p style={styles.p}>
                            Windows 主机上的 Agent 支持 <code style={styles.code}>powershell/ps1</code> 和 <code style={styles.code}>bat/cmd</code> 脚本采集。脚本类型与解释器对应关系：
                        </p>
                        <table style={styles.table}>
                            <thead>
                                <tr>
                                    <th style={styles.th}>类型</th>
                                    <th style={styles.th}>解释器</th>
                                    <th style={styles.th}>适用平台</th>
                                </tr>
                            </thead>
                            <tbody>
                                <tr><td style={styles.td}>python, py</td><td style={styles.tdLabel}>python (executor.python_path)</td><td style={styles.tdLabel}>Linux/macOS/Windows</td></tr>
                                <tr><td style={styles.td}>shell, sh, bash</td><td style={styles.tdLabel}>bash</td><td style={styles.tdLabel}>Linux/macOS</td></tr>
                                <tr><td style={styles.td}>powershell, ps1</td><td style={styles.tdLabel}>powershell -ExecutionPolicy Bypass -File</td><td style={styles.tdLabel}>Windows</td></tr>
                                <tr><td style={styles.td}>bat, cmd</td><td style={styles.tdLabel}>cmd /c</td><td style={styles.tdLabel}>Windows</td></tr>
                            </tbody>
                        </table>
                        <p style={{...styles.p, fontWeight: 600, marginBottom: 4}}>PowerShell 示例 (<code style={styles.code}>collect_win_io.ps1</code>)</p>
                        <pre style={styles.pre}>{`$region = $env:REGION          # 读取自定义参数
$debug  = $env:DEBUG

# 采集 CPU / 内存自定义指标
$cpu = (Get-CimInstance Win32_Processor | Measure-Object -Property LoadPercentage -Average).Average
$mem = Get-CimInstance Win32_OperatingSystem
$memTotal  = $mem.TotalVisibleMemorySize * 1KB
$memFree   = $mem.FreePhysicalMemory * 1KB
$memUsed   = $memTotal - $memFree
$memPercent = [math]::Round(($memUsed / $memTotal) * 100, 2)

$data = @{
    region         = $region
    cpu_percent    = [math]::Round($cpu, 2)
    memory_used    = $memUsed
    memory_percent = $memPercent
    timestamp      = (Get-Date -Format "yyyy-MM-ddTHH:mm:ssZ")
}
$data | ConvertTo-Json -Compress`}</pre>
                        <p style={{...styles.p, fontWeight: 600, marginBottom: 4}}>Batch 示例 (<code style={styles.code}>collect_win_disk.bat</code>)</p>
                        <pre style={styles.pre}>{`@echo off
setlocal
set DISK=%DISK%   REM 读取自定义参数

for /f "tokens=2 delims==" %%a in ('wmic logicaldisk where "DeviceID='%DISK%:'" get FreeSpace /value') do set FREE=%%a
for /f "tokens=2 delims==" %%a in ('wmic logicaldisk where "DeviceID='%DISK%:'" get Size /value') do set SIZE=%%a

echo {"disk":"%DISK%:","disk_total":%SIZE%,"disk_free":%FREE%}`}</pre>
                        <p style={styles.p}>
                            <code style={styles.code}>env</code> 中的自定义参数以环境变量形式传递给脚本：PowerShell 用 <code style={styles.code}>$env:参数名</code> 读取（如 <code style={styles.code}>$env:REGION</code>），Batch 用 <code style={styles.code}>%参数名%</code> 读取（如 <code style={styles.code}>%DISK%</code>）。
                        </p>
                        <p style={styles.p}>
                            脚本输出的 JSON 字段会自动添加 <code style={styles.code}>script_</code> 前缀后与内置采集数据合并上报（即 <code style={styles.code}>script_&lt;输出键&gt;</code>）。例如输出 <code style={styles.code}>{"{\"cpu_percent\":35.4}"}</code> 上报后为 <code style={styles.code}>script_cpu_percent</code>。
                        </p>
                    </div>

                    {/* 字段注册 */}
                    <div style={styles.section}>
                        <h2 style={styles.h2}><i className="bi bi-tags" style={{color: 'var(--accent)'}}/> 注册采集字段（可选）</h2>
                        <p style={styles.p}>
                            为了让上报的数据在 Agent 详情页正确展示（图表/数值），可以在 Agent 配置目录下的 <code style={styles.code}>configs/fields.json</code> 中注册字段定义：
                        </p>
                        <pre style={styles.pre}>{`{
  "version": "1.0",
  "fields": [
    {"key": "memory_size_gb", "name": "内存大小(GB)", "type": "info"},
    {"key": "memory_usage_percent", "name": "内存使用率", "unit": "%", "type": "chart", "group": "cpu_memory"}
  ]
}`}</pre>
                        <p style={styles.p}>
                            字段属性说明：
                        </p>
                        <table style={styles.table}>
                            <thead>
                                <tr>
                                    <th style={styles.th}>属性</th>
                                    <th style={styles.th}>必填</th>
                                    <th style={styles.th}>说明</th>
                                </tr>
                            </thead>
                            <tbody>
                                <tr><td style={styles.td}>key</td><td style={styles.tdLabel}>是</td><td style={styles.tdLabel}>字段标识，与脚本输出的 key 一致</td></tr>
                                <tr><td style={styles.td}>name</td><td style={styles.tdLabel}>是</td><td style={styles.tdLabel}>中文显示名称</td></tr>
                                <tr><td style={styles.td}>unit</td><td style={styles.tdLabel}>否</td><td style={styles.tdLabel}>单位（如 %, GB, bytes）</td></tr>
                                <tr><td style={styles.td}>type</td><td style={styles.tdLabel}>是</td><td style={styles.tdLabel}>info（数值）或 chart（图表）</td></tr>
                                <tr><td style={styles.td}>group</td><td style={styles.tdLabel}>否</td><td style={styles.tdLabel}>分组（chart 类型必填）</td></tr>
                            </tbody>
                        </table>
                    </div>

                    {/* 更新设备字段 */}
                    <div style={styles.section}>
                        <h2 style={styles.h2}><i className="bi bi-arrow-repeat" style={{color: 'var(--accent)'}}/> 自动更新机房管理已有字段</h2>
                        <p style={styles.p}>
                            如果脚本输出的字段名（去除 <code style={styles.code}>script_</code> 前缀后）匹配设备表中的列名，并且该字段在自动回写白名单中，则 Agent 每次上报都会自动更新设备对应字段的值。
                        </p>
                        <p style={styles.p}>
                            <strong>前提条件：</strong>
                        </p>
                        <ol style={{margin: '0 0 12px', paddingLeft: 20}}>
                            <li style={styles.li}>设备已在机房管理中录入，且已关联 Agent（编辑弹窗中选中 Agent）</li>
                            <li style={styles.li}>脚本输出的字段名在白名单中（上表所示字段）</li>
                            <li style={styles.li}>Agent 正常运行并定期上报数据</li>
                        </ol>
                        <p style={styles.p}>
                            例如，编写一个 <code style={styles.code}>collect_mem.py</code> 脚本输出 <code style={styles.code}>memory_size_gb</code>，Agent 上报后设备表中的「内存大小(GB)」字段会自动更新，并在编辑弹窗中显示入库时间。
                        </p>
                    </div>

                    {/* 操作流程 */}
                    <div style={styles.section}>
                        <h2 style={styles.h2}><i className="bi bi-list-check" style={{color: 'var(--accent)'}}/> 完整操作流程</h2>
                        <ol style={{margin: 0, paddingLeft: 20}}>
                            <li style={styles.li}>在机房管理中录入物理设备信息</li>
                            <li style={styles.li}>在设备编辑弹窗中关联 Agent（选择已注册的 Agent）</li>
                            <li style={styles.li}>在 Agent 配置文件中添加 scripts 定义，指向自定义采集脚本</li>
                            <li style={styles.li}>将脚本文件放入 Agent 的 scripts/ 目录</li>
                            <li style={styles.li}>（可选）在 configs/fields.json 中注册字段定义</li>
                            <li style={styles.li}>启动/重启 Agent</li>
                            <li style={styles.li}>Agent 上报数据后，设备字段自动更新，Agent 详情页展示指标图表</li>
                        </ol>
                    </div>

                    {/* End */}
                </div>
            </div>
        </div>
    );
}