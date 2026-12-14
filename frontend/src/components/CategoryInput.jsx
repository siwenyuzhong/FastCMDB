import React, {useState, useRef, useEffect} from 'react';

export default function CategoryInput({value, onChange, options, placeholder, disabled, style}) {
    const [open, setOpen] = useState(false);
    const ref = useRef(null);

    const filtered = options.filter(o =>
        o.toLowerCase().includes((value || '').toLowerCase())
    );

    useEffect(() => {
        if (!open) return;
        const handleClick = (e) => {
            if (ref.current && !ref.current.contains(e.target)) {
                setOpen(false);
            }
        };
        document.addEventListener('mousedown', handleClick);
        return () => document.removeEventListener('mousedown', handleClick);
    }, [open]);

    return (
        <div className="category-input-wrap" ref={ref}>
            <input
                type="text"
                value={value}
                onChange={onChange}
                onFocus={() => setOpen(true)}
                placeholder={placeholder}
                disabled={disabled}
                style={style}
            />
            {open && filtered.length > 0 && (
                <div className="category-input-dropdown">
                    {filtered.map(cat => (
                        <div
                            key={cat}
                            className="category-input-option"
                            onMouseDown={() => {
                                onChange({target: {value: cat}});
                                setOpen(false);
                            }}
                        >
                            {cat}
                        </div>
                    ))}
                </div>
            )}
        </div>
    );
}
