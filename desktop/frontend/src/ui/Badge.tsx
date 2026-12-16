import React from 'react';
import './Badge.css';

export const badgeText = (count: number) => (count > 99 ? '99+' : String(count));

/** Count pill (04 §5.23); neutral, or accent for "new". The caller puts the meaning in the accessible name. */
export function Badge({ count, tone = 'neutral' }: { count: number; tone?: 'neutral' | 'accent' }) {
  return (
    <span className="mb-badge" data-tone={tone}>
      {badgeText(count)}
    </span>
  );
}
