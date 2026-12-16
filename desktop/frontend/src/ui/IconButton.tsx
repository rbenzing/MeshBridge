import React, { forwardRef, type ButtonHTMLAttributes } from 'react';
import { Icon, type IconName } from './Icon';
import { Spinner } from './Spinner';
import { Tooltip } from './Tooltip';
import './IconButton.css';

export type IconButtonProps = Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'disabled' | 'children' | 'aria-label'> & {
  icon: IconName;
  /** Accessible name and tooltip text (identical). */
  label: string;
  size?: 'md' | 'sm';
  busy?: boolean;
  disabledReason?: string;
};

/** Icon-only button (04 §5.14): 32×32 (24×24 in dense rows), aria-label plus a tooltip with the same text. */
export const IconButton = forwardRef<HTMLButtonElement, IconButtonProps>(function IconButton(
  { icon, label, size = 'md', busy = false, disabledReason, onClick, type = 'button', className, ...rest },
  ref,
) {
  const inert = busy || disabledReason !== undefined;
  const button = (
    <button
      ref={ref}
      type={type}
      className={className ? `mb-icon-button ${className}` : 'mb-icon-button'}
      data-size={size}
      aria-label={label}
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
      {busy ? <Spinner /> : <Icon name={icon} />}
    </button>
  );
  return disabledReason !== undefined ? (
    <Tooltip content={`${label}: ${disabledReason}`}>{button}</Tooltip>
  ) : (
    <Tooltip content={label} mode="label">
      {button}
    </Tooltip>
  );
});
