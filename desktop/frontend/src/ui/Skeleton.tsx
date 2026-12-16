import React, { useEffect, useState } from 'react';
import './Skeleton.css';

/**
 * First-load placeholder (04 §5.19): rows shaped like settings rows (label bar + control bar), shown only after
 * 150 ms so fast reads do not flash. Static: no shimmer. The containing panel carries aria-busy.
 */
export function Skeleton({ rows = 3, delayMs = 150 }: { rows?: number; delayMs?: number }) {
  const [shown, setShown] = useState(delayMs === 0);
  useEffect(() => {
    if (delayMs === 0) return;
    const t = setTimeout(() => setShown(true), delayMs);
    return () => clearTimeout(t);
  }, [delayMs]);
  if (!shown) return null;
  return (
    <div className="mb-skeleton" aria-hidden="true">
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="mb-skeleton__row">
          <span className="mb-skeleton__label" data-w={i % 3} />
          <span className="mb-skeleton__control" />
        </div>
      ))}
    </div>
  );
}
