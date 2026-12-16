import React, { useEffect, useId, useMemo, useRef, useState } from 'react';
import { Icon } from './Icon';
import { useFloating, useOutsidePress } from './useFloating';
import './Combobox.css';

export type ComboOption = { value: string; label: string; description?: string };

/** Options whose label, description or value contains every typed word (case-insensitive), at most `limit`. */
export function filterOptions(options: ComboOption[], query: string, limit = 50) {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  return options
    .filter((o) => {
      const hay = `${o.label} ${o.description ?? ''} ${o.value}`.toLowerCase();
      return words.every((w) => hay.includes(w));
    })
    .slice(0, limit);
}

/**
 * Combobox (04 §5.12, ARIA APG combobox with listbox popup): recipient, node and radio session pickers. Typing filters;
 * Down opens; Up/Down move the active option (aria-activedescendant); Enter selects; Esc closes, then clears.
 */
export function Combobox({
  value,
  options,
  onChange,
  id,
  describedBy,
  invalid,
  placeholder,
  label,
}: {
  value: string;
  options: ComboOption[];
  onChange: (value: string) => void;
  id?: string;
  describedBy?: string;
  invalid?: boolean;
  placeholder?: string;
  /** Accessible name of the listbox popup. */
  label: string;
}) {
  const own = useId(),
    listId = `${own}-list`,
    inputId = id ?? own;
  const selected = options.find((o) => o.value === value);
  const [text, setText] = useState(selected?.label ?? ''),
    [open, setOpen] = useState(false),
    [active, setActive] = useState(-1);
  const input = useRef<HTMLInputElement>(null),
    list = useRef<HTMLUListElement>(null);
  useEffect(() => {
    setText(selected?.label ?? '');
  }, [selected?.label]);
  const shown = useMemo(
    () => filterOptions(options, text === selected?.label ? '' : text),
    [options, text, selected?.label],
  );
  useFloating(open, input, list);
  // Closing without a choice shows the current value again, so the text never disagrees with it.
  const dismiss = () => {
    setOpen(false);
    setActive(-1);
    setText(selected?.label ?? '');
  };
  useOutsidePress(open, [input, list], dismiss);
  useEffect(() => {
    if (open && active >= 0) document.getElementById(`${own}-o${active}`)?.scrollIntoView({ block: 'nearest' });
  }, [open, active, own]);
  const choose = (o: ComboOption) => {
    onChange(o.value);
    setText(o.label);
    setOpen(false);
    setActive(-1);
  };
  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      if (!open) {
        setOpen(true);
        setActive(
          Math.max(
            0,
            shown.findIndex((o) => o.value === value),
          ),
        );
      } else setActive((a) => Math.min(shown.length - 1, a + 1));
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      if (open) setActive((a) => Math.max(0, a - 1));
    } else if (e.key === 'Enter') {
      if (open && active >= 0 && shown[active]) {
        e.preventDefault();
        choose(shown[active]);
      }
    } else if (e.key === 'Escape') {
      if (open) {
        e.preventDefault();
        e.stopPropagation();
        setOpen(false);
        setActive(-1);
      } else if (text) {
        e.preventDefault();
        e.stopPropagation();
        setText('');
        onChange('');
      }
    } else if (e.key === 'Tab') dismiss();
  };
  return (
    <span className="mb-combobox">
      <input
        ref={input}
        id={inputId}
        className="mb-control"
        role="combobox"
        aria-autocomplete="list"
        aria-expanded={open}
        aria-controls={listId}
        aria-activedescendant={open && active >= 0 && shown[active] ? `${own}-o${active}` : undefined}
        aria-describedby={describedBy}
        aria-invalid={invalid || undefined}
        placeholder={placeholder}
        value={text}
        autoComplete="off"
        spellCheck={false}
        onChange={(e) => {
          setText(e.target.value);
          setOpen(true);
          setActive(0);
        }}
        onKeyDown={onKeyDown}
        onBlur={dismiss}
        onClick={() => setOpen((o) => !o)}
      />
      <Icon name="chevrons-up-down" className="mb-combobox__chevron" />
      <ul
        ref={list}
        id={listId}
        role="listbox"
        aria-label={label}
        className="mb-combobox__list mb-floating"
        hidden={!open}
      >
        {open &&
          shown.map((o, i) => (
            <li
              key={o.value}
              id={`${own}-o${i}`}
              role="option"
              aria-selected={o.value === value}
              data-active={i === active || undefined}
              className="mb-combobox__option"
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => choose(o)}
              onMouseMove={() => setActive(i)}
            >
              <span className="mb-combobox__check">{o.value === value && <Icon name="check" />}</span>
              <span className="mb-combobox__text">
                <span>{o.label}</span>
                {o.description && <span className="mb-combobox__description">{o.description}</span>}
              </span>
            </li>
          ))}
        {open && !shown.length && (
          <li className="mb-combobox__empty" role="presentation">
            No match for “{text}”
          </li>
        )}
      </ul>
    </span>
  );
}
