import React, { forwardRef, useEffect, useId, useRef, useState, type InputHTMLAttributes } from 'react';
import { Icon, type IconName } from './Icon';
import { utf8Bytes } from '../config/validate';
import './TextField.css';

export type TextFieldProps = Omit<InputHTMLAttributes<HTMLInputElement>, 'value' | 'onChange' | 'disabled' | 'type'> & {
  value: string;
  onChange: (value: string) => void;
  /** From Field or SettingsRow. */
  describedBy?: string;
  invalid?: boolean;
  type?: 'text' | 'url' | 'email';
  leadingIcon?: IconName;
  monospace?: boolean;
  /** UTF-8 byte limit (names): shows "12 / 31 bytes", danger above the limit, announced only when crossing it. */
  maxBytes?: number;
  /** Not editable for a stated reason; stays focusable (aria-disabled) so the reason in the description is read. */
  disabledReason?: string;
};

/** Text field (04 §5.11). Read-only values are rendered as text by the caller, never as a disabled input. */
export const TextField = forwardRef<HTMLInputElement, TextFieldProps>(function TextField(
  {
    value,
    onChange,
    describedBy,
    invalid,
    type = 'text',
    leadingIcon,
    monospace,
    maxBytes,
    disabledReason,
    className,
    ...rest
  },
  ref,
) {
  const counterId = useId();
  const bytes = maxBytes !== undefined ? utf8Bytes(value) : 0,
    over = maxBytes !== undefined && bytes > maxBytes;
  const [crossing, setCrossing] = useState('');
  const wasOver = useRef(over);
  useEffect(() => {
    if (over !== wasOver.current) {
      wasOver.current = over;
      setCrossing(over ? `Over the limit of ${maxBytes} bytes` : `Within the limit of ${maxBytes} bytes`);
    }
  }, [over, maxBytes]);
  const describe = [describedBy, maxBytes !== undefined ? counterId : ''].filter(Boolean).join(' ') || undefined;
  return (
    <span className={['mb-text-field', className].filter(Boolean).join(' ')} data-icon={leadingIcon ? '' : undefined}>
      {leadingIcon && <Icon name={leadingIcon} className="mb-text-field__icon" />}
      <input
        ref={ref}
        type={type}
        className="mb-control"
        data-mono={monospace || undefined}
        value={value}
        aria-describedby={describe}
        aria-invalid={invalid || over || undefined}
        aria-disabled={disabledReason !== undefined || undefined}
        readOnly={disabledReason !== undefined || rest.readOnly}
        onChange={(e) => onChange(e.target.value)}
        {...rest}
      />
      {maxBytes !== undefined && (
        <span className="mb-text-field__counter" id={counterId} data-over={over || undefined}>
          {bytes} / {maxBytes} bytes
        </span>
      )}
      {maxBytes !== undefined && (
        <span className="mb-visually-hidden" aria-live="polite">
          {crossing}
        </span>
      )}
    </span>
  );
});
