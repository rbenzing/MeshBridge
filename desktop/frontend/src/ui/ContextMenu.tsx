import React, { useCallback, useRef, useState, type ReactNode } from 'react';
import { MenuList, type MenuEntry } from './Menu';
import './ContextMenu.css';

/**
 * Context menu (04 §5.20) for the content it wraps: right-click opens it at the pointer; Shift+F10 or the Menu key
 * open it at the focused element. Closing returns focus to that element. Every item must also exist as a visible
 * control elsewhere (06 §3).
 */
export function ContextMenu({ items, label, children }: { items: MenuEntry[]; label: string; children: ReactNode }) {
  const [at, setAt] = useState<{ x: number; y: number }>();
  const origin = useRef<HTMLElement | null>(null);
  const close = useCallback((returnFocus: boolean) => {
    setAt(undefined);
    if (returnFocus) origin.current?.focus();
  }, []);
  return (
    <div
      className="mb-context-menu"
      onContextMenu={(e) => {
        e.preventDefault();
        if (at || (e.target as Element).closest('[role=menu]')) return;
        origin.current =
          document.activeElement instanceof HTMLElement && e.currentTarget.contains(document.activeElement)
            ? document.activeElement
            : (e.target as HTMLElement);
        setAt({ x: e.clientX, y: e.clientY });
      }}
      onKeyDown={(e) => {
        if (
          !(e.key === 'ContextMenu' || (e.key === 'F10' && e.shiftKey)) ||
          at ||
          (e.target as Element).closest('[role=menu]')
        )
          return;
        e.preventDefault();
        const target = e.target as HTMLElement;
        origin.current = target;
        const r = target.getBoundingClientRect();
        setAt({ x: r.left + Math.min(24, r.width / 2), y: r.bottom });
      }}
    >
      {children}
      {at && <MenuList items={items} label={label} initial="first" onClose={close} point={at} />}
    </div>
  );
}
