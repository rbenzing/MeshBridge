import React from 'react';
import { icons, type IconName } from './icons';
import './Icon.css';

export type { IconName };

/**
 * Vendored Lucide icon (docs/ux/04-design-system.md §3). Always decorative: meaning comes from adjacent text or the
 * accessible name of the control that contains it.
 */
export function Icon({ name, size = 16, className }: { name: IconName; size?: 16 | 20; className?: string }) {
  return (
    <svg
      className={className ? `mb-icon ${className}` : 'mb-icon'}
      width={size}
      height={size}
      viewBox="0 0 24 24"
      aria-hidden="true"
      focusable="false"
    >
      {icons[name].map((d, i) => (
        <path key={i} d={d} />
      ))}
    </svg>
  );
}
