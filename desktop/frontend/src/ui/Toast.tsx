import React, { useEffect, useRef, useState } from 'react';
import { Icon, type IconName } from './Icon';
import { IconButton } from './IconButton';
import './Toast.css';

export type ToastItem = {
  id: string;
  tone: 'info' | 'success' | 'warning' | 'error';
  text: string;
  action?: { label: string; onSelect: () => void };
};
const icons: Record<ToastItem['tone'], IconName> = {
  info: 'info',
  success: 'circle-check',
  warning: 'triangle-alert',
  error: 'circle-x',
};
export const autoDismissMs = 6000;
/** Info and success without an action dismiss themselves; warnings, errors and toasts with an action stay. */
export const autoDismisses = (t: ToastItem) => (t.tone === 'info' || t.tone === 'success') && !t.action;

function Toast({ toast, onDismiss }: { toast: ToastItem; onDismiss: (id: string) => void }) {
  const [hovered, setHovered] = useState(false),
    [focused, setFocused] = useState(false),
    left = useRef(autoDismissMs),
    started = useRef(Date.now());
  const paused = hovered || focused;
  useEffect(() => {
    if (!autoDismisses(toast) || paused) return;
    started.current = Date.now();
    const t = setTimeout(() => onDismiss(toast.id), left.current);
    return () => {
      clearTimeout(t);
      left.current -= Date.now() - started.current;
    };
  }, [paused, toast, onDismiss]);
  return (
    <li
      className="mb-toast"
      data-tone={toast.tone}
      tabIndex={-1}
      onMouseEnter={() => setHovered(true)}
      onMouseLeave={() => setHovered(false)}
      onFocus={() => setFocused(true)}
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node)) setFocused(false);
      }}
    >
      <Icon name={icons[toast.tone]} className="mb-toast__icon" />
      <span className="mb-toast__text">{toast.text}</span>
      {toast.action && (
        <button type="button" className="mb-toast__action" onClick={toast.action.onSelect}>
          {toast.action.label}
        </button>
      )}
      <IconButton icon="x" label="Dismiss notification" size="sm" onClick={() => onDismiss(toast.id)} />
    </li>
  );
}

/**
 * Toast region (04 §5.17): bottom-right above the status bar, at most 3 stacked, 360 px. Announcements go through
 * the shell's live regions (06 §2), so the region itself is not live; every toast is also recorded in Activity.
 */
export function ToastRegion({ toasts, onDismiss }: { toasts: ToastItem[]; onDismiss: (id: string) => void }) {
  return (
    <section role="region" aria-label="Notifications" className="mb-toasts">
      <ol className="mb-toasts__list">
        {toasts.slice(-3).map((t) => (
          <Toast key={t.id} toast={t} onDismiss={onDismiss} />
        ))}
      </ol>
    </section>
  );
}
