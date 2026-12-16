import React from 'react';
import { Tooltip } from './Tooltip';
import './Breadcrumb.css';

export type Crumb = { label: string; onSelect?: () => void; href?: string };
const maxLength = 24;
export const truncate = (s: string, n = maxLength) => (s.length > n ? `${s.slice(0, n - 1)}…` : s);

/**
 * Breadcrumb (04 §5.4): nav "Breadcrumb" with an ordered list; earlier segments are links, the last is plain text
 * with aria-current="page". Names longer than 24 characters are truncated with the full name in a tooltip.
 */
export function Breadcrumb({ items }: { items: Crumb[] }) {
  return (
    <nav aria-label="Breadcrumb" className="mb-breadcrumb">
      <ol>
        {items.map((c, i) => {
          const last = i === items.length - 1,
            text = truncate(c.label),
            long = text !== c.label;
          const node = last ? (
            <span aria-current="page" className="mb-breadcrumb__current" tabIndex={long ? 0 : undefined}>
              {text}
            </span>
          ) : (
            <a
              href={c.href ?? '#'}
              onClick={(e) => {
                if (c.onSelect) {
                  e.preventDefault();
                  c.onSelect();
                }
              }}
            >
              {text}
            </a>
          );
          return (
            <li key={i}>
              {i > 0 && (
                <span className="mb-breadcrumb__sep" aria-hidden="true">
                  /
                </span>
              )}
              {long ? <Tooltip content={c.label}>{node}</Tooltip> : node}
            </li>
          );
        })}
      </ol>
    </nav>
  );
}
