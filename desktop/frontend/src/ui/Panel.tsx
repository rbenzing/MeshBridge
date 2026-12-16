import React, { useId, type ReactNode } from 'react';
import { Skeleton } from './Skeleton';
import './Panel.css';

/**
 * Panel (04 §5.9): a bordered section on the window background, labelled by its <h2>, with optional meta text
 * ("Read 14:02 · verified", "2 unsaved", "Reading…") and actions in the header, and an optional footer (disclosure).
 * Loading shows skeleton rows with aria-busy; panels are never nested and never contain cards.
 */
export function Panel({
  title,
  meta,
  actions,
  loading = false,
  children,
  footer,
  id,
}: {
  title: string;
  meta?: ReactNode;
  actions?: ReactNode;
  loading?: boolean;
  children?: ReactNode;
  footer?: ReactNode;
  id?: string;
}) {
  const own = useId(),
    titleId = `${id ?? own}-title`;
  return (
    <section className="mb-panel" aria-labelledby={titleId} aria-busy={loading || undefined} id={id}>
      <header className="mb-panel__header">
        <h2 className="mb-panel__title" id={titleId}>
          {title}
        </h2>
        {meta && <span className="mb-panel__meta">{meta}</span>}
        {actions && <span className="mb-panel__actions">{actions}</span>}
      </header>
      <div className="mb-panel__body">{loading ? <Skeleton rows={3} /> : children}</div>
      {footer && <div className="mb-panel__footer">{footer}</div>}
    </section>
  );
}
