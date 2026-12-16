import React from 'react';
import { Icon, type IconName } from './Icon';
import './Tag.css';

/** Row and list tags (04 §5.23): "Restarts radio" (warning), "Secret" (lock), "Advanced", "Customised", "Read-only". */
export function Tag({
  children,
  tone = 'neutral',
  icon,
}: {
  children: string;
  tone?: 'neutral' | 'warning';
  icon?: IconName;
}) {
  return (
    <span className="mb-tag" data-tone={tone}>
      {icon && <Icon name={icon} />}
      {children}
    </span>
  );
}
