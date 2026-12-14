// Human-friendly rendering of a change-history field value.
// Relation fields arrive from the backend already resolved to "id(name)" strings,
// so anything still typed as object/array here is a json / struct / array field value.

function renderAtom(x) {
    if (x === null || x === undefined) return '—';
    if (typeof x === 'boolean') return x ? '是' : '否';
    if (Array.isArray(x)) {
        return x.length ? x.map(renderAtom).join('、') : '—';
    }
    if (typeof x === 'object') {
        const parts = [];
        for (const [k, val] of Object.entries(x)) {
            parts.push(`${k}: ${renderAtom(val)}`);
        }
        return parts.length ? parts.join('，') : '—';
    }
    return String(x);
}

export function formatChangeValue(v) {
    if (v === null || v === undefined || v === '') return '—';
    if (Array.isArray(v)) {
        return v.length ? v.map(renderAtom).join('、') : '—';
    }
    if (typeof v === 'object') {
        const parts = [];
        for (const [k, val] of Object.entries(v)) {
            parts.push(`${k}: ${renderAtom(val)}`);
        }
        return parts.length ? parts.join('，') : '—';
    }
    return String(v);
}
