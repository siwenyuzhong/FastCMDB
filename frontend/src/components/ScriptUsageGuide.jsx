import React from 'react';

// 工具类型元信息：与 ScriptDetail 中的 SCRIPT_TYPES 保持一致。
const TYPE_META = {
    python: {label: 'Python', icon: 'bi-filetype-py', family: 'python'},
    shell: {label: 'Shell', icon: 'bi-filetype-sh', family: 'shell'},
    powershell: {label: 'PowerShell', icon: 'bi-windows', family: 'powershell'},
    ps1: {label: 'PowerShell (.ps1)', icon: 'bi-windows', family: 'powershell'},
    bat: {label: 'Batch (.bat)', icon: 'bi-windows', family: 'bat'},
    cmd: {label: 'Batch (.cmd)', icon: 'bi-windows', family: 'bat'},
};

const READ_SNIPPETS = {
    python: {
        label: 'Python',
        code: `import os

# 两种写法等价：os.environ.get() / os.getenv()
host = os.getenv('host') or os.getenv('INPUT_HOST', '')
port = os.getenv('port') or os.getenv('INPUT_PORT', '')
token = os.getenv('token') or os.getenv('INPUT_TOKEN', '')

# 也可直接使用 os.environ，缺失时会抛出 KeyError
# host = os.environ['host']

print(f'host={host}, port={port}')`,
    },
    shell: {
        label: 'Shell',
        code: `#!/bin/bash
host="\${host:-\${INPUT_HOST:-}}"
port="\${port:-\${INPUT_PORT:-}}"
token="\${token:-\${INPUT_TOKEN:-}}"
echo "host=\${host}, port=\${port}"`,
    },
    powershell: {
        label: 'PowerShell',
        code: `# 参数 ID 为 host / port / token
$hostValue = $env:host; if (-not $hostValue) { $hostValue = $env:INPUT_HOST }
$portValue = $env:port; if (-not $portValue) { $portValue = $env:INPUT_PORT }
Write-Host "host=$hostValue, port=$portValue"`,
    },
    bat: {
        label: 'Batch',
        code: `@echo off
REM 参数 ID 为 host / port / token
set HOST_VALUE=%host%
if "%HOST_VALUE%"=="" set HOST_VALUE=%INPUT_HOST%
echo host=%HOST_VALUE%`,
    },
};

const TYPE_ROWS = [
    {value: 'python', label: 'Python', run: 'python'},
    {value: 'shell', label: 'Shell', run: 'bash'},
    {value: 'powershell', label: 'PowerShell / .ps1', run: 'powershell'},
    {value: 'bat', label: 'Batch / .bat / .cmd', run: 'cmd'},
];

// 绑定模型数据源的参数：单选是纯文本，多选是 JSON 数组字符串。
const BATCH_PARSE_PYTHON = `import json
import os

raw = os.getenv('ip') or os.getenv('INPUT_IP') or ''
if raw.strip().startswith('['):
    ip_list = json.loads(raw)          # 批量选择 -> ["10.0.0.1", "10.0.0.2"]
else:
    ip_list = [raw] if raw else []     # 单选 / 手动输入 -> 10.0.0.1

print('待处理 IP：', ip_list)`;

const BATCH_PARSE_SHELL = `raw="\${ip:-\${INPUT_IP:-}}"
# 批量选择时值是 JSON 数组，去掉 [ ] 与引号后按逗号切分
raw=\$(printf '%s' "$raw" | tr -d '[]"')
IFS=',' read -r -a IP_LIST <<< "$raw"
echo "待处理 IP: \${IP_LIST[@]}"`;

const BATCH_PARSE_POWERSHELL = `$raw = $env:ip; if (-not $raw) { $raw = $env:INPUT_IP }
if ($raw.StartsWith('[')) {
    $list = @($raw | ConvertFrom-Json)   # 批量选择 -> 字符串数组
} elseif ($raw) {
    $list = @($raw)                      # 单选 -> 单元素数组
} else {
    $list = @()
}
$list | ForEach-Object { Write-Host "IP: $_" }`;

const BATCH_PARSE_BAT = `@echo off
set RAW=%ip%
if "%RAW%"=="" set RAW=%INPUT_IP%
REM 批量选择时值形如 ["10.0.0.1","10.0.0.2"]，去掉 [ ] 和引号后按逗号遍历
set RAW=%RAW:[=%
set RAW=%RAW:]=%
set RAW=%RAW:"=%
for %%A in (%RAW%) do echo IP: %%A`;

function CodeBlock({code}) {
    return <pre className="script-usage-code"><code>{code}</code></pre>;
}

/**
 * 工具库「使用说明」页签：
 * 说明当前工具支持的类型、参数定义方式、参数传递协议以及脚本内的读取方式。
 */
export default function ScriptUsageGuide({scriptType}) {
    const current = TYPE_META[scriptType] || TYPE_META.python;
    const currentFamily = current.family;
    const currentSnippet = READ_SNIPPETS[currentFamily] || READ_SNIPPETS.python;

    return (
        <div className="script-usage-guide">
            <div className="script-usage-hero">
                <div className="script-usage-hero-icon">
                    <i className={`bi ${current.icon}`}/>
                </div>
                <div className="script-usage-hero-body">
                    <div className="script-usage-hero-title">当前类型：{current.label}</div>
                    <div className="script-usage-hero-desc">
                        平台会把「参数定义」中的入参以<b>环境变量</b>的形式注入脚本进程，脚本通过读取环境变量获取参数值。
                        下方示例中的参数 ID 为 <code>host</code>、<code>port</code>、<code>token</code>。
                    </div>
                </div>
            </div>

            <section className="script-usage-section">
                <h4 className="script-usage-title"><i className="bi bi-collection"/>支持的工具类型</h4>
                <div className="script-usage-type-grid">
                    {TYPE_ROWS.map((row) => (
                        <div
                            key={row.value}
                            className={`script-usage-type-card${currentFamily === (TYPE_META[row.value]?.family) ? ' is-current' : ''}`}
                        >
                            <i className={`bi ${TYPE_META[row.value].icon}`}/>
                            <span>{row.label}</span>
                            <em>由 {row.run} 执行</em>
                        </div>
                    ))}
                </div>
                <p className="script-usage-note">
                    新建工具时选择的类型决定脚本的保存后缀与执行方式；切换「脚本内容」页签可查看对应语言的编辑器。
                </p>
            </section>

            <section className="script-usage-section">
                <h4 className="script-usage-title"><i className="bi bi-sliders"/>如何定义参数</h4>
                <p className="script-usage-note">在「参数定义 → 入参定义」中逐行添加，每个字段的含义如下：</p>
                <div className="script-usage-table-wrap">
                    <table className="script-usage-table">
                        <thead>
                            <tr>
                                <th style={{width: 120}}>字段</th>
                                <th>说明</th>
                            </tr>
                        </thead>
                        <tbody>
                            <tr>
                                <td><code>ID</code></td>
                                <td>
                                    参数唯一标识，<b>同时作为传给脚本的环境变量名</b>，脚本必须按这个名字读取。
                                    <b>区分大小写</b>（如 ID 填 <code>IP</code>，脚本里就读取 <code>IP</code>，不能写成 <code>ip</code> / <code>host</code>）。
                                    建议只用英文字母、数字、下划线；不要包含空格、<code>-</code> 或 <code>=</code>（含 <code>=</code> 的 ID 无法注入）。
                                </td>
                            </tr>
                            <tr>
                                <td>名称</td>
                                <td>仅用于界面展示和调试面板提示，<b>不会传给脚本</b>，脚本里不能按“名称”取值。</td>
                            </tr>
                            <tr>
                                <td>默认值</td>
                                <td>调试时预填到参数输入框；执行时若未填写则按空字符串传入。</td>
                            </tr>
                            <tr>
                                <td>必填 / 选填</td>
                                <td>必填参数在调试执行前会做非空校验，未填写无法启动执行；选填参数可留空。</td>
                            </tr>
                            <tr>
                                <td>密文 / 明文</td>
                                <td>密文参数的输入框会隐藏显示，但脚本仍可通过环境变量读取真实值，请勿在日志中打印。</td>
                            </tr>
                            <tr>
                                <td>数据源</td>
                                <td>可选。绑定「模型 + 显示字段」后，调试时只能从该模型数据中选择（支持搜索、分页、批量勾选），不能手动输入；不绑定则手动输入。</td>
                            </tr>
                        </tbody>
                    </table>
                </div>
                <p className="script-usage-note" style={{marginTop: 10}}>
                    <b>示例：</b>新增两个入参，ID 分别为 <code>IP</code>、<code>OID</code>（名称可填“主机IP”“OID”仅作展示），则脚本中读取的是 <code>IP</code> / <code>OID</code> 这两个环境变量。
                </p>
                <div className="script-usage-table-wrap">
                    <table className="script-usage-table">
                        <thead>
                            <tr>
                                <th style={{width: 120}}>参数 ID</th>
                                <th style={{width: 220}}>注入的环境变量</th>
                                <th>Shell 读取示例</th>
                            </tr>
                        </thead>
                        <tbody>
                            <tr>
                                <td><code>IP</code></td>
                                <td><code>IP</code>、<code>INPUT_IP</code></td>
                                <td><code>{'ip="${IP:-${INPUT_IP:-}}"'} </code></td>
                            </tr>
                            <tr>
                                <td><code>OID</code></td>
                                <td><code>OID</code>、<code>INPUT_OID</code></td>
                                <td><code>{'oid="${OID:-${INPUT_OID:-}}"'} </code></td>
                            </tr>
                        </tbody>
                    </table>
                </div>
            </section>

            <section className="script-usage-section">
                <h4 className="script-usage-title"><i className="bi bi-arrow-left-right"/>参数如何传给脚本</h4>
                <ul className="script-usage-list">
                    <li>调试执行时，平台把参数按「参数 ID → 参数值」组装后注入脚本进程的环境变量。</li>
                    <li>脚本内按<b>参数 ID</b>读取（原样，如 <code>IP</code> / <code>host</code>）。为兼容不同执行方式，平台也会额外提供 <code>INPUT_参数ID大写</code>（如 <code>INPUT_IP</code> / <code>INPUT_HOST</code>）；Agent 执行时还会额外提供 <code>PARAM_参数ID</code>。</li>
                    <li>所有参数值都以<b>字符串</b>形式传递；数字、布尔等需要脚本自行转换。</li>
                    <li>参数 ID 为空或包含 <code>=</code> 时无法作为环境变量注入，会被跳过。</li>
                    <li>常见问题：参数 ID 是 <code>IP</code>，但脚本里写成 <code>$host</code> / <code>$ip</code>（大小写或名字不一致），会导致取到空值。</li>
                </ul>
                <p className="script-usage-note">
                    <b>Shell 写法说明：</b><code>{'${IP:-${INPUT_IP:-}}'}</code> 表示“先取 <code>$IP</code>，若未设置或为空则取 <code>$INPUT_IP</code>，两者都为空则为空字符串”。
                    这样同一份脚本在调试 / 远程执行等场景下都能取到值。变量引用建议加双引号（如 <code>"$ip"</code>），避免空值或空格导致命令解析异常。
                </p>
            </section>

            <section className="script-usage-section">
                <h4 className="script-usage-title"><i className="bi bi-database"/>绑定模型数据源的参数</h4>
                <ul className="script-usage-list">
                    <li>入参绑定了「模型 + 显示字段」后，调试面板中该参数<b>只能从模型数据选择</b>，不提供手动输入框。</li>
                    <li>选择弹窗支持关键字搜索、每页条数切换、页码跳转与<b>批量勾选</b>，适合数据量较大的模型。</li>
                    <li>勾选 <b>1 条</b>时，参数值为该记录显示字段的<b>纯文本</b>，如 <code>10.0.0.1</code>。</li>
                    <li>勾选 <b>多条</b>时，参数值为 <b>JSON 数组字符串</b>，如 <code>["10.0.0.1","10.0.0.2"]</code>。</li>
                    <li>脚本需要同时兼容两种形态，建议统一解析成列表后再使用，例如下方各类型写法。</li>
                    <li>注意：环境变量只能存字符串，<b>任何类型拿到的都是字符串</b>，平台不会自动拆成数组；批量值需要脚本自行解析。</li>
                </ul>
                <div className="script-usage-table-wrap">
                    <table className="script-usage-table">
                        <thead>
                            <tr>
                                <th style={{width: 110}}>类型</th>
                                <th style={{width: 210}}>环境变量里拿到的值</th>
                                <th>解析方式</th>
                            </tr>
                        </thead>
                        <tbody>
                            <tr>
                                <td>Python</td>
                                <td><code>["10.0.0.1","10.0.0.2"]</code>（str）</td>
                                <td><code>json.loads()</code> 得到 list</td>
                            </tr>
                            <tr>
                                <td>Shell</td>
                                <td><code>["10.0.0.1","10.0.0.2"]</code>（字符串）</td>
                                <td><code>tr -d</code> 去掉 <code>[]"</code> 后按逗号切成数组，有 <code>jq</code> 时可用 <code>jq -r '.[]'</code></td>
                            </tr>
                            <tr>
                                <td>PowerShell</td>
                                <td><code>["10.0.0.1","10.0.0.2"]</code>（String）</td>
                                <td><code>ConvertFrom-Json</code> 得到字符串数组</td>
                            </tr>
                            <tr>
                                <td>Batch</td>
                                <td><code>["10.0.0.1","10.0.0.2"]</code>（字符串）</td>
                                <td>用 <code>set VAR=%VAR:[=%</code> 等替换去掉 <code>[]"</code>，再 <code>for</code> 按逗号遍历</td>
                            </tr>
                        </tbody>
                    </table>
                </div>
                <div className="script-usage-snippet-label" style={{marginTop: 12}}>Python</div>
                <CodeBlock code={BATCH_PARSE_PYTHON}/>
                <div className="script-usage-snippet-label" style={{marginTop: 12}}>Shell</div>
                <CodeBlock code={BATCH_PARSE_SHELL}/>
                <div className="script-usage-snippet-label" style={{marginTop: 12}}>PowerShell</div>
                <CodeBlock code={BATCH_PARSE_POWERSHELL}/>
                <div className="script-usage-snippet-label" style={{marginTop: 12}}>Batch</div>
                <CodeBlock code={BATCH_PARSE_BAT}/>
            </section>

            <section className="script-usage-section">
                <h4 className="script-usage-title"><i className="bi bi-code-slash"/>脚本中如何获取参数</h4>
                <p className="script-usage-note">
                    以下为当前类型 <b>{current.label}</b> 的读取示例，优先读取原始变量名，取不到时回退到 <code>INPUT_</code> 前缀变量：
                </p>
                <CodeBlock code={currentSnippet.code}/>
                {currentFamily === 'python' && (
                    <p className="script-usage-note">
                        <code>os.getenv('host')</code> 与 <code>os.environ.get('host')</code> 完全等价，
                        前者更简洁，推荐优先使用；<code>os.environ['host']</code> 在变量不存在时会抛异常，需配合 <code>try/except</code> 使用。
                    </p>
                )}

                <details className="script-usage-details">
                    <summary>查看其他类型的读取示例</summary>
                    <div className="script-usage-details-body">
                        {Object.entries(READ_SNIPPETS)
                            .filter(([family]) => family !== currentFamily)
                            .map(([family, snippet]) => (
                                <div key={family} style={{marginTop: 12}}>
                                    <div className="script-usage-snippet-label">{snippet.label}</div>
                                    <CodeBlock code={snippet.code}/>
                                </div>
                            ))}
                    </div>
                </details>
            </section>

            <section className="script-usage-section">
                <h4 className="script-usage-title"><i className="bi bi-info-circle"/>排版与调试建议</h4>
                <ul className="script-usage-list">
                    <li>脚本使用 <code>print</code> / <code>echo</code> 输出的内容会作为执行结果收集，便于在调试面板查看。</li>
                    <li>退出码为 0 视为执行成功，非 0 视为失败，建议在异常分支显式设置非 0 退出码。</li>
                    <li>需要三方依赖时，在「三方依赖」页签上传依赖包，执行时会自动展开并配置好 Python 模块搜索路径。</li>
                    <li>接口/命令等敏感参数建议标记为「密文」，避免在界面明文展示。</li>
                </ul>
            </section>
        </div>
    );
}
