import React, {useEffect, useState} from 'react';
import {api} from '../api';
import {version as FE_VERSION} from '../../package.json';
// 前端更新日志：构建时内联（发版后需重新构建才会更新弹窗内容），格式约定见 CHANGELOG.md 头部
import feChangelogRaw from '../../CHANGELOG.md?raw';

// 与后端 handlers_about.go 的 parseAboutChangelog 保持一致的解析规则：
// 仅识别「## <版本> (<日期>)」小节标题，小节内「- / *」行是一条更新说明，其余非空普通行也保留。
function parseChangelog(md) {
    const entries = [];
    let cur = null;
    (md || '').split(/\r?\n/).forEach(raw => {
        const line = raw.trim();
        if (line.startsWith('## ')) {
            const heading = line.slice(3).trim();
            const version = (heading.split(/[\s(]/)[0] || '').replace(/^v/i, '').trim();
            const dateMatch = heading.match(/\d{4}-\d{2}-\d{2}/);
            cur = {version, date: dateMatch ? dateMatch[0] : '', notes: []};
            entries.push(cur);
            return;
        }
        if (!cur || !line || line.startsWith('#')) return;
        const bullet = line.match(/^[-*]\s+(.*)$/);
        cur.notes.push((bullet ? bullet[1] : line).trim());
    });
    return entries;
}

const sectionTitleStyle = {display: 'flex', alignItems: 'center', gap: 8, fontSize: 14, fontWeight: 600, color: 'var(--text)'};
const badgeStyle = {
    padding: '2px 10px',
    borderRadius: 999,
    fontSize: 12,
    fontWeight: 600,
    background: 'rgba(59, 130, 246, 0.12)',
    color: '#2563eb',
};
const entryHeaderStyle = {display: 'flex', alignItems: 'center', gap: 8, fontSize: 13, fontWeight: 600, color: 'var(--text)'};
const noteItemStyle = {display: 'flex', gap: 8, fontSize: 13, color: 'var(--text-2)', lineHeight: 1.7};

function VersionBadge({version}) {
    return <span style={badgeStyle}>v{version || '未知'}</span>;
}

// 单个版本小节：版本号 + 日期 + 更新内容列表；版本号与当前版本一致的条目标记「当前版本」
function ChangelogEntries({entries, currentVersion}) {
    if (!entries.length) {
        return <div style={{fontSize: 13, color: 'var(--text-3)'}}>暂无更新内容</div>;
    }
    return (
        <div style={{display: 'flex', flexDirection: 'column', gap: 12}}>
            {entries.map((e, i) => (
                <div key={`${e.version}-${i}`} style={{
                    background: 'var(--surface-2)',
                    border: '1px solid var(--border-2)',
                    borderRadius: 10,
                    padding: '10px 14px',
                }}>
                    <div style={entryHeaderStyle}>
                        <VersionBadge version={e.version}/>
                        {e.date && <span style={{fontSize: 12, color: 'var(--text-3)'}}>{e.date}</span>}
                        {currentVersion && e.version === currentVersion && (
                            <span style={{fontSize: 11, color: '#10b981', fontWeight: 600}}>当前版本</span>
                        )}
                    </div>
                    {e.notes.length > 0 && (
                        <ul style={{margin: '8px 0 0', padding: 0, listStyle: 'none', display: 'flex', flexDirection: 'column', gap: 2}}>
                            {e.notes.map((n, j) => (
                                <li key={j} style={noteItemStyle}>
                                    <span style={{color: 'var(--text-3)', flexShrink: 0}}>•</span>
                                    <span>{n}</span>
                                </li>
                            ))}
                        </ul>
                    )}
                </div>
            ))}
        </div>
    );
}

export default function AboutPlatformModal({onClose}) {
    // 前端数据随构建打包，可直接解析；后端数据需要请求 /api/system/about
    const feEntries = parseChangelog(feChangelogRaw);
    const [be, setBe] = useState({loading: true, error: '', version: '', changes: []});

    useEffect(() => {
        let dead = false;
        api.getSystemAbout()
            .then(d => {
                if (dead) return;
                setBe({loading: false, error: '', version: d?.version || '未知', changes: Array.isArray(d?.changes) ? d.changes : []});
            })
            .catch(err => {
                if (dead) return;
                setBe({loading: false, error: err?.message || '获取后端版本信息失败', version: '', changes: []});
            });
        return () => { dead = true; };
    }, []);

    return (
        <div className="feedback-overlay" onMouseDown={(e) => { if (e.target === e.currentTarget) onClose(); }}>
            <div className="feedback-modal">
                <div className="feedback-modal-header">
                    <span className="feedback-modal-title"><i className="bi bi-info-circle"/> 关于平台</span>
                    <button type="button" className="feedback-modal-close" onClick={onClose}><i className="bi bi-x-lg"/></button>
                </div>
                <div className="feedback-modal-body">
                    <div>
                        <div style={{...sectionTitleStyle, marginBottom: 10}}>
                            <i className="bi bi-hdd-network" style={{color: 'var(--accent)'}}/> 后端服务
                            {!be.loading && !be.error && <VersionBadge version={be.version}/>}
                        </div>
                        {be.loading && <div style={{fontSize: 13, color: 'var(--text-3)'}}>正在获取后端版本信息...</div>}
                        {be.error && !be.loading && <div style={{fontSize: 13, color: '#ef4444'}}>获取后端版本信息失败：{be.error}</div>}
                        {!be.loading && !be.error && <ChangelogEntries entries={be.changes} currentVersion={be.version}/>}
                    </div>
                    <div style={{borderTop: '1px solid var(--border-2)', paddingTop: 14}}>
                        <div style={{...sectionTitleStyle, marginBottom: 10}}>
                            <i className="bi bi-window-desktop" style={{color: 'var(--accent)'}}/> 前端界面
                            <VersionBadge version={FE_VERSION}/>
                        </div>
                        <ChangelogEntries entries={feEntries} currentVersion={FE_VERSION}/>
                    </div>
                </div>
            </div>
        </div>
    );
}
