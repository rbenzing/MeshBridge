import React, { useEffect, useId, useLayoutEffect, useRef, type ReactNode } from 'react';
import { cycleTab } from './cycleTab';
import { IconButton } from './IconButton';
import './SlideOut.css';

/**
 * Slide-out panel (04 §5.16): a non-modal complementary region on the right (440 px; full width below 1024 px),
 * between the header and the status bar. Focus moves to its title on open and from inside it back to the invoking
 * control on close.
 * The page behind stays usable, so Esc closes the panel from there too: it may hide the control that has the focus
 * (WCAG 2.4.11). At full width nothing behind it can be seen, and Tab stays inside. Rendered only while open.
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
    panel = useRef<HTMLElement>(null),
    heading = useRef<HTMLHeadingElement>(null);
  const latest = useRef(onClose);
  latest.current = onClose;
  useLayoutEffect(() => {
    const returnTo = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const own = panel.current;
    heading.current?.focus();
    return () => {
      const at = document.activeElement;
      // Whoever closes the panel from the page behind it stays there.
      if (returnTo?.isConnected && (!at || at === document.body || own?.contains(at))) returnTo.focus();
    };
  }, []);
  useEffect(() => {
    // Whatever is open above the page (a dialog, a menu, a tooltip) handles its own Esc and marks it as handled.
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented || !panel.current?.getClientRects().length) return;
      e.preventDefault();
      latest.current();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, []);
  return (
    <aside
      ref={panel}
      aria-labelledby={id}
      className="mb-slideout"
      onKeyDown={(e) => {
        if (e.key === 'Tab' && e.currentTarget.offsetWidth >= document.documentElement.clientWidth) cycleTab(e);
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
