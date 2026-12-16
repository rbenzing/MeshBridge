import React, { type ReactNode } from 'react';
import { Icon, type IconName } from './Icon';
import { IconButton } from './IconButton';
import './Banner.css';

export type BannerVariant = 'info' | 'success' | 'warning' | 'error' | 'critical';
const icons: Record<BannerVariant, IconName> = {
  info: 'info',
  success: 'circle-check',
  warning: 'triangle-alert',
  error: 'circle-x',
  critical: 'octagon-alert',
};

/**
 * Banner and inline callout (04 §5.8). `raised` marks one that appears as the result of an action: success and warning
 * then use role="status", error and critical role="alert". Only info can be dismissed; nothing auto-dismisses, and
 * banners are never hidden by the experience level.
 */
export function Banner({
  variant,
  title,
  children,
  actions,
  raised = false,
  inline = false,
  onDismiss,
  testId,
}: {
  variant: BannerVariant;
  title: string;
  children?: ReactNode;
  actions?: ReactNode;
  raised?: boolean;
  inline?: boolean;
  onDismiss?: () => void;
  testId?: string;
}) {
  const role =
    variant === 'critical'
      ? 'alert'
      : !raised
        ? undefined
        : variant === 'error'
          ? 'alert'
          : variant === 'success' || variant === 'warning'
            ? 'status'
            : undefined;
  return (
    <div
      className="mb-banner"
      data-variant={variant}
      data-inline={inline || undefined}
      role={role}
      data-testid={testId}
    >
      <Icon name={icons[variant]} className="mb-banner__icon" />
      <div className="mb-banner__text">
        <p className="mb-banner__title">{title}</p>
        {children && <div className="mb-banner__body">{children}</div>}
      </div>
      {actions && <div className="mb-banner__actions">{actions}</div>}
      {variant === 'info' && onDismiss && <IconButton icon="x" label="Dismiss" size="sm" onClick={onDismiss} />}
    </div>
  );
}
