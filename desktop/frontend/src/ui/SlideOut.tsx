import React, { useId, useLayoutEffect, useRef, type ReactNode } from 'react';
import { IconButton } from './IconButton';
import './SlideOut.css';

/**
 * Slide-out panel (04 §5.16): a non-modal complementary region on the right (440 px; full width below 1024 px),
 * between the header and the status bar. Focus moves to its title on open and back to the invoking control on close;
 * Esc closes it while focus is inside. The page behind stays usable. Rendered only while open.
 */
export function SlideOut({
  title,
  onClose,
  children,
  footer,
}: {
  title: string;
  onClose: () => void;
  children: ReactNode;
  footer?: ReactNode;
}) {
  const id = useId(),
    heading = useRef<HTMLHeadingElement>(null);
  const latest = useRef(onClose);
  latest.current = onClose;
  useLayoutEffect(() => {
    const returnTo = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    heading.current?.focus();
    return () => {
      if (returnTo?.isConnected) returnTo.focus();
    };
  }, []);
  return (
    <aside
      aria-labelledby={id}
      className="mb-slideout"
      onKeyDown={(e) => {
        if (e.key === 'Escape' && !e.defaultPrevented) {
          e.preventDefault();
          latest.current();
        }
      }}
    >
      <header className="mb-slideout__header">
        <h2 ref={heading} id={id} tabIndex={-1} className="mb-slideout__title">
          {title}
        </h2>
        <IconButton icon="x" label={`Close ${title}`} onClick={onClose} />
      </header>
      <div className="mb-slideout__body">{children}</div>
      {footer && <div className="mb-slideout__footer">{footer}</div>}
    </aside>
  );
}
