import React, { forwardRef, type ReactNode } from 'react';
import './PageHeader.css';

/**
 * Page header (04 §5.5): the page <h1> (focus target after navigation and the skip link, so tabIndex -1), a static
 * one-line description (not a live region) and right-aligned page actions.
 */
export const PageHeader = forwardRef<HTMLHeadingElement, { title: string; description?: string; actions?: ReactNode }>(
  function PageHeader({ title, description, actions }, ref) {
    return (
      <div className="mb-page-header">
        <div className="mb-page-header__text">
          <h1 ref={ref} tabIndex={-1} className="mb-page-header__title">
            {title}
          </h1>
          {description && <p className="mb-page-header__description">{description}</p>}
        </div>
        {actions && <div className="mb-page-header__actions">{actions}</div>}
      </div>
    );
  },
);
