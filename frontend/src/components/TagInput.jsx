import React, { useState, useRef, useEffect } from 'react';

export default function TagInput({ value, onChange, placeholder, fetchTags }) {
    const [inputValue, setInputValue] = useState('');
    const [tags, setTags] = useState([]);
    const [suggestions, setSuggestions] = useState([]);
    const [showSuggestions, setShowSuggestions] = useState(false);
    const [loading, setLoading] = useState(false);
    const inputRef = useRef(null);
    const containerRef = useRef(null);

    useEffect(() => {
        if (value) {
            setTags(value.split(',').map(t => t.trim()).filter(Boolean));
        } else {
            setTags([]);
        }
    }, [value]);

    useEffect(() => {
        const loadTags = async () => {
            if (fetchTags) {
                setLoading(true);
                try {
                    const allTags = await fetchTags();
                    setSuggestions(allTags);
                } catch (e) {
                    console.error('Failed to load tags:', e);
                }
                setLoading(false);
            }
        };
        loadTags();
    }, [fetchTags]);

    useEffect(() => {
        const handleClickOutside = (e) => {
            if (containerRef.current && !containerRef.current.contains(e.target)) {
                setShowSuggestions(false);
            }
        };
        document.addEventListener('mousedown', handleClickOutside);
        return () => document.removeEventListener('mousedown', handleClickOutside);
    }, []);

    const getFilteredSuggestions = () => {
        const available = suggestions.filter(s => !tags.includes(s));
        if (!inputValue.trim()) return available.slice(0, 20);
        const query = inputValue.toLowerCase();
        return available.filter(s =>
            s.toLowerCase().includes(query)
        ).slice(0, 20);
    };

    const addTag = (tag) => {
        const trimmed = tag.trim();
        if (trimmed && !tags.includes(trimmed)) {
            const newTags = [...tags, trimmed];
            setTags(newTags);
            onChange(newTags.join(', '));
        }
        setInputValue('');
        setShowSuggestions(false);
    };

    const removeTag = (index) => {
        const newTags = tags.filter((_, i) => i !== index);
        setTags(newTags);
        onChange(newTags.join(', '));
    };

    const handleKeyDown = (e) => {
        if (e.key === 'Enter') {
            e.preventDefault();
            if (inputValue.trim()) {
                addTag(inputValue);
            }
        } else if (e.key === 'Backspace' && !inputValue && tags.length > 0) {
            removeTag(tags.length - 1);
        }
    };

    const filteredSuggestions = getFilteredSuggestions();

    return (
        <div ref={containerRef} className="tag-input-container">
            <div className="tag-input-wrapper">
                {tags.map((tag, index) => (
                    <span key={index} className="tag-item">
                        {tag}
                        <button
                            type="button"
                            className="tag-remove"
                            onClick={() => removeTag(index)}
                        >
                            ×
                        </button>
                    </span>
                ))}
                <input
                    ref={inputRef}
                    type="text"
                    value={inputValue}
                    onChange={(e) => {
                        setInputValue(e.target.value);
                        setShowSuggestions(true);
                    }}
                    onFocus={() => setShowSuggestions(true)}
                    onKeyDown={handleKeyDown}
                    placeholder={tags.length === 0 ? (placeholder || '输入标签后按回车') : ''}
                    className="tag-input-field"
                />
            </div>
            {showSuggestions && filteredSuggestions.length > 0 && (
                <div className="tag-suggestions">
                    {filteredSuggestions.map((suggestion, index) => (
                        <div
                            key={index}
                            className="tag-suggestion-item"
                            onClick={() => addTag(suggestion)}
                        >
                            {suggestion}
                        </div>
                    ))}
                </div>
            )}
        </div>
    );
}
