import React, { forwardRef, type TextareaHTMLAttributes } from 'react';
import './TextArea.css';

/** Text area (04 §5.11): the console composer only; monospace. */
export const TextArea = forwardRef<
  HTMLTextAreaElement,
  Omit<TextareaHTMLAttributes<HTMLTextAreaElement>, 'value' | 'onChange' | 'disabled'> & {
    value: string;
    onChange: (value: string) => void;
    describedBy?: string;
    invalid?: boolean;
    disabledReason?: string;
  }
>(function TextArea({ value, onChange, describedBy, invalid, disabledReason, rows = 3, ...rest }, ref) {
  return (
    <textarea
      ref={ref}
      className="mb-control mb-text-area"
      rows={rows}
      spellCheck={false}
      value={value}
      aria-describedby={describedBy}
      aria-invalid={invalid || undefined}
      aria-disabled={disabledReason !== undefined || undefined}
      readOnly={disabledReason !== undefined}
      onChange={(e) => onChange(e.target.value)}
      {...rest}
    />
  );
});
