import React, { forwardRef, useEffect, useId, useImperativeHandle, useRef, useState } from 'react';
import { Icon } from './Icon';
import { IconButton } from './IconButton';
import { Kbd } from './Kbd';
import './SearchField.css';

/**
 * Search field (04 §5.22) inside role="search": filters as you type (150 ms debounce), the result count is its
 * description, Enter moves to the next match, Esc clears and then blurs. The shortcut hint hides while typing.
 * The count is announced by the shell's polite region (06 §2), not here.
 */
export const SearchField = forwardRef<
  HTMLInputElement,
  {
    label: string;
    placeholder?: string;
    shortcut?: string;
    resultText?: string;
    onSearch: (query: string) => void;
    onNext?: () => void;
    debounceMs?: number;
  }
>(function SearchField({ label, placeholder, shortcut, resultText, onSearch, onNext, debounceMs = 150 }, ref) {
  const countId = useId(),
    input = useRef<HTMLInputElement>(null);
  useImperativeHandle(ref, () => input.current as HTMLInputElement);
  const [text, setText] = useState('');
  const first = useRef(true),
    search = useRef(onSearch);
  search.current = onSearch;
  // Runs once per change of the text, not per parent render (the callback is read from a ref).
  useEffect(() => {
    if (first.current) {
      first.current = false;
      return;
    }
    const t = setTimeout(() => search.current(text), debounceMs);
    return () => clearTimeout(t);
  }, [text, debounceMs]);
  return (
    <div role="search" className="mb-search-field">
      <span className="mb-search-field__box">
        <Icon name="search" className="mb-search-field__icon" />
        <input
          ref={input}
          type="search"
          className="mb-control"
          aria-label={label}
          placeholder={placeholder}
          value={text}
          aria-describedby={resultText ? countId : undefined}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault();
              onNext?.();
            } else if (e.key === 'Escape') {
              e.preventDefault();
              if (text) setText('');
              else input.current?.blur();
            }
          }}
        />
        {text ? (
          <IconButton
            icon="x"
            label="Clear search"
            size="sm"
            className="mb-search-field__clear"
            onClick={() => {
              setText('');
              input.current?.focus();
            }}
          />
        ) : (
          shortcut && (
            <span className="mb-search-field__hint" aria-hidden="true">
              <Kbd keys={shortcut} />
            </span>
          )
        )}
      </span>
      {resultText && (
        <span className="mb-search-field__count" id={countId}>
          {resultText}
        </span>
      )}
    </div>
  );
});
