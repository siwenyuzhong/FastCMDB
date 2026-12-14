// 复制到剪贴板：优先使用异步 Clipboard API，非安全上下文（HTTP 非 localhost）下回退到 execCommand。
export function copyText(text) {
    const value = text == null ? '' : String(text);
    if (navigator.clipboard && window.isSecureContext) {
        return navigator.clipboard.writeText(value).catch(() => fallbackCopy(value));
    }
    return Promise.resolve(fallbackCopy(value));
}

function fallbackCopy(value) {
    const ta = document.createElement('textarea');
    ta.value = value;
    ta.setAttribute('readonly', '');
    ta.style.position = 'fixed';
    ta.style.top = '-1000px';
    ta.style.left = '-1000px';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    ta.setSelectionRange(0, value.length);
    try {
        document.execCommand('copy');
    } catch (e) { /* 忽略 */ }
    document.body.removeChild(ta);
}
