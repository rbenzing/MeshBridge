import React, { forwardRef, type InputHTMLAttributes } from 'react';
import { stepValue } from './stepValue';
import './NumberField.css';

export type NumberFieldProps = Omit<
  InputHTMLAttributes<HTMLInputElement>,
  'value' | 'onChange' | 'disabled' | 'type' | 'min' | 'max' | 'step'
> & {
  /** Kept as text so partial and invalid input stays visible until validation. */
  value: string;
  onChange: (value: string) => void;
  min?: number;
  max?: number;
  step?: number;
  integer?: boolean;
  /** Unit shown inside the field ("dBm", "s"). */
  unit?: string;
  describedBy?: string;
  invalid?: boolean;
  disabledReason?: string;
};

/**
 * Number field (04 §5.11): right-aligned digits, unit suffix inside, no spinners, numeric keyboard hint; Up/Down
 * step within the bounds (Shift ×10). The bounds text ("1–7") belongs in the description.
 */
export const NumberField = forwardRef<HTMLInputElement, NumberFieldProps>(function NumberField(
  {
    value,
    onChange,
    min,
    max,
    step = 1,
    integer = true,
    unit,
    describedBy,
    invalid,
    disabledReason,
    onKeyDown,
    ...rest
  },
  ref,
) {
  const locked = disabledReason !== undefined;
  return (
    <span className="mb-number-field" data-unit={unit ? '' : undefined}>
      <input
        ref={ref}
        type="text"
        inputMode={integer ? 'numeric' : 'decimal'}
        className="mb-control"
        value={value}
        aria-describedby={describedBy}
        aria-invalid={invalid || undefined}
        aria-disabled={locked || undefined}
        readOnly={locked}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e) => {
          onKeyDown?.(e);
          if (locked || e.defaultPrevented || (e.key !== 'ArrowUp' && e.key !== 'ArrowDown')) return;
          e.preventDefault();
          onChange(stepValue(value, e.key === 'ArrowUp' ? 1 : -1, { min, max, step, big: e.shiftKey }));
        }}
        {...rest}
      />
      {unit && (
        <span className="mb-number-field__unit" aria-hidden="true">
          {unit}
        </span>
      )}
    </span>
  );
});
