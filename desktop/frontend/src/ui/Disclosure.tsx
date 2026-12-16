import React, { useId, type ReactNode } from 'react';
import { Icon } from './Icon';
import './Disclosure.css';

/**
 * Advanced-settings disclosure (04 §5.24, 05 §1.3): a full-width row at the end of a panel, "Show N advanced
 * settings · M customised"; expanded, the rows appear under a divider with the group label "Advanced". `forced`
 * keeps it open while an advanced row has a draft, an error or a pending write, and says so.
 */
export function Disclosure({
  count,
  customised = 0,
  expanded,
  onToggle,
  forced = false,
  children,
}: {
  count: number;
  customised?: number;
  expanded: boolean;
  onToggle: (expanded: boolean) => void;
  forced?: boolean;
  children: ReactNode;
}) {
  const id = useId(),
    open = expanded || forced;
  const text = forced
    ? 'Advanced settings shown because one has unsaved changes'
    : open
      ? 'Hide advanced settings'
      : `Show ${count} advanced setting${count === 1 ? '' : 's'}`;
  return (
    <div className="mb-disclosure" data-open={open || undefined}>
      <button
        type="button"
        className="mb-disclosure__toggle"
        aria-expanded={open}
        aria-controls={id}
        aria-disabled={forced || undefined}
        onClick={() => {
          if (!forced) onToggle(!expanded);
        }}
      >
        <Icon name={open ? 'chevron-down' : 'chevron-right'} />
        <span>{text}</span>
        {!open && customised > 0 && <span className="mb-disclosure__meta"> · {customised} customised</span>}
      </button>
      <div className="mb-disclosure__region" id={id}>
        <div className="mb-disclosure__inner">
          {open && (
            <>
              <p className="mb-disclosure__group">Advanced</p>
              {children}
            </>
          )}
        </div>
      </div>
    </div>
  );
}
