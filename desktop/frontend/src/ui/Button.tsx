import React, { forwardRef, type ButtonHTMLAttributes, type ReactNode } from 'react';
import { Icon, type IconName } from './Icon';
import { Spinner } from './Spinner';
import { Tooltip } from './Tooltip';
import './Button.css';

export type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger' | 'danger-secondary';
export type ButtonProps = Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'disabled'> & {
  variant?: ButtonVariant;
  size?: 'md' | 'sm';
  icon?: IconName;
  /** Running: label kept, leading spinner, aria-busy, not clickable. */
  busy?: boolean;
  /** Unavailable: disabled colours, still focusable (aria-disabled) and the reason is its description and tooltip. */
  disabledReason?: string;
  children: ReactNode;
};

/**
 * Button set (04 §5.14). Labels are verbs in sentence case; "…" marks one that opens a dialog. A disabled button
 * always states why, so there is no plain `disabled`.
 */
export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  {
    variant = 'secondary',
    size = 'md',
    icon,
    busy = false,
    disabledReason,
    children,
    onClick,
    type = 'button',
    className,
    ...rest
  },
  ref,
) {
  const inert = busy || disabledReason !== undefined;
  const button = (
    <button
      ref={ref}
      type={type}
      className={className ? `mb-button ${className}` : 'mb-button'}
      data-variant={variant}
      data-size={size}
      aria-disabled={disabledReason !== undefined || undefined}
      aria-busy={busy || undefined}
      onClick={(e) => {
        if (inert) {
          e.preventDefault();
          return;
        }
        onClick?.(e);
      }}
      {...rest}
    >
      {busy ? <Spinner /> : icon && <Icon name={icon} />}
      <span className="mb-button__label">{children}</span>
    </button>
  );
  // Always the same wrapper, so a reason that appears or clears does not remount the focused button.
  return (
    <Tooltip content={disabledReason ?? ''} active={disabledReason !== undefined}>
      {button}
    </Tooltip>
  );
});
