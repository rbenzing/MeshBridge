import React, { useMemo, useRef, type ReactNode } from 'react';
import { Badge } from './Badge';
import { createTypeahead, isTypeaheadKey } from './typeahead';
import './Listbox.css';

export type ListOption = { value: string; label: string; secondary?: string; unread?: number };

/**
 * List (04 §5.15) for master–detail lists such as conversations: role="listbox" with roving focus (Up/Down,
 * Home/End, type-ahead), aria-selected on the current item; each option is named by its label plus the unread count.
 * Selection follows focus.
 */
export function Listbox({
  label,
  options,
  value,
  onChange,
  renderExtra,
}: {
  label: string;
  options: ListOption[];
  value: string;
  onChange: (value: string) => void;
  renderExtra?: (o: ListOption) => ReactNode;
}) {
  const ref = useRef<HTMLUListElement>(null),
    typeahead = useMemo(() => createTypeahead(), []);
  const current = Math.max(
    0,
    options.findIndex((o) => o.value === value),
  );
  const move = (i: number) => {
    const o = options[i];
    if (!o) return;
    onChange(o.value);
    ref.current?.querySelector<HTMLElement>(`[data-index="${i}"]`)?.focus();
  };
  const onKeyDown = (e: React.KeyboardEvent) => {
    const n = options.length;
    let next = -1;
    if (e.key === 'ArrowDown') next = Math.min(n - 1, current + 1);
    else if (e.key === 'ArrowUp') next = Math.max(0, current - 1);
    else if (e.key === 'Home') next = 0;
    else if (e.key === 'End') next = n - 1;
    else if (isTypeaheadKey(e)) {
      next = typeahead(
        e.key,
        options.map((o) => o.label),
        current,
      );
      if (next < 0) return;
    } else return;
    e.preventDefault();
    move(next);
  };
  return (
    <ul ref={ref} role="listbox" aria-label={label} className="mb-listbox" onKeyDown={onKeyDown}>
      {options.map((o, i) => (
        <li
          key={o.value}
          role="option"
          aria-selected={o.value === value}
          tabIndex={i === current ? 0 : -1}
          data-index={i}
          className="mb-listbox__option"
          onClick={() => move(i)}
        >
          {/* The name starts with the label and the unread count; the preview follows (label in name, 06 §1 2.5.3). */}
          <span className="mb-listbox__text">
            <span className="mb-listbox__label">
              {o.label}
              {!!o.unread && <span className="mb-visually-hidden">, {o.unread} unread</span>}
            </span>
            {o.secondary && <span className="mb-listbox__secondary">{o.secondary}</span>}
          </span>
          {renderExtra?.(o)}
          {!!o.unread && (
            <span aria-hidden="true">
              <Badge count={o.unread} tone="accent" />
            </span>
          )}
        </li>
      ))}
    </ul>
  );
}
