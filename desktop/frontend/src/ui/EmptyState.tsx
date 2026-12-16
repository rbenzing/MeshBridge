import React, { type ReactNode } from 'react';
import { Icon, type IconName } from './Icon';
import './EmptyState.css';

/**
 * Empty and unavailable states (04 §5.19): one 20 px icon, a title, one sentence that teaches, at most one primary
 * action. Never "No data"; an unavailable feature states the reason instead of showing disabled controls.
 */
export function EmptyState({
  icon,
  title,
  children,
  action,
}: {
  icon: IconName;
  title: string;
  children: ReactNode;
  action?: ReactNode;
}) {
  return (
    <div className="mb-empty">
      <Icon name={icon} size={20} className="mb-empty__icon" />
      <p className="mb-empty__title">{title}</p>
      <p className="mb-empty__text">{children}</p>
      {action && <div className="mb-empty__action">{action}</div>}
    </div>
  );
}
