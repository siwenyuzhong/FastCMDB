import React, {createContext, useCallback, useContext, useMemo, useState} from 'react';
import {createPortal} from 'react-dom';

const ICONS = {
    success: 'bi-check-circle-fill',
    error: 'bi-x-circle-fill',
    warn: 'bi-exclamation-triangle-fill',
    info: 'bi-info-circle-fill',
};

const ToastCtx = createContext({push: () => {}});

export function ToastProvider({children, duration = 2600}) {
    const [items, setItems] = useState([]);

    const dismiss = useCallback((id) => {
        setItems((prev) => prev.filter((t) => t.id !== id));
    }, []);

    const push = useCallback((message, type = 'info') => {
        const id = Math.random().toString(36).slice(2);
        setItems((prev) => [...prev, {id, message, type}]);
        setTimeout(() => dismiss(id), duration);
    }, [dismiss, duration]);

    const success = useCallback((message) => push(message, 'success'), [push]);
    const error = useCallback((message) => push(message, 'error'), [push]);
    const warn = useCallback((message) => push(message, 'warn'), [push]);
    const info = useCallback((message) => push(message, 'info'), [push]);

    const value = useMemo(() => ({push, dismiss, success, error, warn, info}), [push, dismiss, success, error, warn, info]);

    return (
        <ToastCtx.Provider value={value}>
            {children}
            {createPortal(
                <div className="cmdb-toasts">
                    {items.map((t) => (
                        <div
                            key={t.id}
                            className={`cmdb-toast cmdb-toast-${t.type}`}
                            onClick={() => dismiss(t.id)}
                        >
                            <i className={`bi ${ICONS[t.type] || ICONS.info} cmdb-toast-icon`}></i>
                            <span className="cmdb-toast-msg">{t.message}</span>
                        </div>
                    ))}
                </div>,
                document.body
            )}
        </ToastCtx.Provider>
    );
}

export function useToast() {
    return useContext(ToastCtx);
}
