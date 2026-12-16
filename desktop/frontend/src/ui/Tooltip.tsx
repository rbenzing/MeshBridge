import React, { cloneElement, useCallback, useEffect, useId, useRef, useState, type ReactElement } from 'react';
import { useFloating } from './useFloating';
import './Tooltip.css';

/**
 * Tooltip (docs/ux/04-design-system.md §5.25): after 500 ms of hover or immediately on keyboard focus; hoverable;
 * Esc dismisses it (WCAG 1.4.13). `describe` links it to the trigger with aria-describedby; `label` is for icon-only
 * buttons whose aria-label already carries the identical text. Never holds interactive content.
 */
export function Tooltip({
  content,
  mode = 'describe',
  align = 'center',
  active = true,
  children,
}: {
  content: string;
  mode?: 'describe' | 'label';
  align?: 'start' | 'center' | 'end';
  /** false renders the same wrapper without a tooltip, so toggling it does not remount the trigger. */
  active?: boolean;
  children: ReactElement;
}) {
  const id = useId(),
    anchor = useRef<HTMLSpanElement>(null),
    tip = useRef<HTMLSpanElement>(null);
  const [open, setOpen] = useState(false);
  const showTimer = useRef<ReturnType<typeof setTimeout>>(),
    hideTimer = useRef<ReturnType<typeof setTimeout>>();
  const clear = () => {
    clearTimeout(showTimer.current);
    clearTimeout(hideTimer.current);
  };
  const show = useCallback((delay: number) => {
    clear();
    if (delay) showTimer.current = setTimeout(() => setOpen(true), delay);
    else setOpen(true);
  }, []);
  const hide = useCallback(() => {
    clear();
    hideTimer.current = setTimeout(() => setOpen(false), 100);
  }, []);
  useEffect(() => clear, []);
  useEffect(() => {
    if (!active) setOpen(false);
  }, [active]);
  // Esc dismisses a shown tooltip wherever focus is (WCAG 1.4.13), not only from its trigger.
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        clear();
        setOpen(false);
      }
    };
    document.addEventListener('keydown', onKey, true);
    return () => document.removeEventListener('keydown', onKey, true);
  }, [open]);
  useFloating(open, anchor, tip, { align, gap: 6 });
  const child =
    active && mode === 'describe'
      ? cloneElement(children, {
          'aria-describedby': [children.props['aria-describedby'], id].filter(Boolean).join(' '),
        })
      : children;
  return (
    <span
      ref={anchor}
      className="mb-tooltip-anchor"
      onMouseEnter={() => {
        if (active) show(500);
      }}
      onMouseLeave={hide}
      onFocus={(e) => {
        if (active && (e.target as HTMLElement).matches(':focus-visible')) show(0);
      }}
      onBlur={() => {
        clear();
        setOpen(false);
      }}
    >
      {child}
      {/* Always in the DOM (hidden) so aria-describedby resolves; shown in the top layer when open. */}
      {active && (
        <span
          ref={tip}
          id={id}
          role="tooltip"
          className="mb-tooltip mb-floating"
          hidden={!open}
          onMouseEnter={clear}
          onMouseLeave={hide}
        >
          {content}
        </span>
      )}
    </span>
  );
}
