import React, { type ReactNode } from 'react';
import './FactList.css';

export type Fact = { label: string; value: ReactNode };

/**
 * Read-only facts as label and value (04 §5.13): identity in a dialog, measurements in a panel. A long list of short
 * values can flow into two `columns` where there is room, so that it needs no scrolling.
 */
export function FactList({ facts, columns = false }: { facts: readonly Fact[]; columns?: boolean }) {
  return (
    <dl className="mb-facts" data-columns={columns || undefined}>
      {facts.map(({ label, value }, i) => (
        <div key={i}>
          <dt>{label}</dt>
          <dd>{value}</dd>
        </div>
      ))}
    </dl>
  );
}
