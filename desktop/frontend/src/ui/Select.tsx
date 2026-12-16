import React, { forwardRef, type SelectHTMLAttributes } from 'react';
import { Icon } from './Icon';
import './Select.css';

export type SelectOption = { value: string; label: string };

/**
 * Select (04 §5.12): a styled native <select> for up to 25 options. Labels are plain; the caller adds the raw enum
 * name in Advanced and the "(current; not allowed by MeshBridge)" option when the radio's value is not allowed.
 */
export const Select = forwardRef<
  HTMLSelectElement,
  Omit<SelectHTMLAttributes<HTMLSelectElement>, 'value' | 'onChange' | 'disabled'> & {
    value: string;
    options: SelectOption[];
    onChange: (value: string) => void;
    describedBy?: string;
    invalid?: boolean;
    disabledReason?: string;
  }
>(function Select(
  { value, options, onChange, describedBy, invalid, disabledReason, onKeyDown, onMouseDown, ...rest },
  ref,
) {
  const locked = disabledReason !== undefined;
  return (
    <span className="mb-select">
      <select
        ref={ref}
        className="mb-control"
        value={value}
        aria-describedby={describedBy}
        aria-invalid={invalid || undefined}
        aria-disabled={locked || undefined}
        onChange={(e) => {
          if (!locked) onChange(e.target.value);
        }}
        onKeyDown={(e) => {
          onKeyDown?.(e);
          if (locked && e.key !== 'Tab') e.preventDefault();
        }}
        onMouseDown={(e) => {
          onMouseDown?.(e);
          if (locked) e.preventDefault();
        }}
        {...rest}
      >
        {options.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </select>
      <Icon name="chevron-down" className="mb-select__chevron" />
    </span>
  );
});
