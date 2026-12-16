import React, { forwardRef, useState, type InputHTMLAttributes } from 'react';
import './SecretField.css';

export type SecretFieldProps = Omit<
  InputHTMLAttributes<HTMLInputElement>,
  'value' | 'onChange' | 'disabled' | 'type' | 'autoComplete'
> & {
  value: string;
  onChange: (value: string) => void;
  /** "off" for keys and remote passwords, "new-password" for a value being chosen (backup passphrases). */
  autoComplete?: 'off' | 'new-password';
  describedBy?: string;
  invalid?: boolean;
  disabledReason?: string;
};

/**
 * Secret field (04 §5.11): a password input whose "Show" toggle reveals only the value being typed, never a stored
 * secret. The caller clears the value after submit; nothing here copies, stores or logs it.
 */
export const SecretField = forwardRef<HTMLInputElement, SecretFieldProps>(function SecretField(
  { value, onChange, autoComplete = 'off', describedBy, invalid, disabledReason, ...rest },
  ref,
) {
  const [shown, setShown] = useState(false),
    locked = disabledReason !== undefined;
  return (
    <span className="mb-secret-field">
      <input
        ref={ref}
        type={shown ? 'text' : 'password'}
        className="mb-control"
        autoComplete={autoComplete}
        spellCheck={false}
        value={value}
        aria-describedby={describedBy}
        aria-invalid={invalid || undefined}
        aria-disabled={locked || undefined}
        readOnly={locked}
        onChange={(e) => onChange(e.target.value)}
        {...rest}
      />
      <button
        type="button"
        className="mb-secret-field__toggle"
        aria-pressed={shown}
        disabled={locked || undefined}
        onClick={() => setShown((s) => !s)}
      >
        Show
      </button>
    </span>
  );
});
