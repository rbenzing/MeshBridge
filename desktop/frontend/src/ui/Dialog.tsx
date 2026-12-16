import React, { useId, useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from 'react';
import './Dialog.css';

const focusable = [
  'button:not([disabled])',
  '[href]',
  'input:not([disabled]):not([type=hidden])',
  'select:not([disabled])',
  'textarea:not([disabled])',
  '[tabindex]',
]
  .map((s) => `${s}:not([tabindex="-1"])`)
  .join(',');
/** Tab stops: an unchecked radio is skipped when its group has a checked one (Tab reaches a group once). */
const tabStop = (el: HTMLElement) => {
  if (!(el instanceof HTMLInputElement) || el.type !== 'radio' || el.checked || !el.name) return true;
  return !el.closest('dialog')?.querySelector(`input[type=radio][name="${CSS.escape(el.name)}"]:checked`);
};

/**
 * In-app modal dialog (04 §5.13) on the native <dialog> with showModal(): the background is inert, Tab cycles inside,
 * Esc cancels (unless an action is running — then Esc does nothing and the dialog says so), focus goes to
 * `initialFocus` (or the first control in the body) and returns to the invoking control when the dialog closes.
 * Rendered only while open; no dialog opens another dialog.
 */
export function Dialog({
  title,
  titleHidden = false,
  description,
  children,
  footer,
  onCancel,
  wide = false,
  busy = false,
  busyNote = 'Wait for the action to finish.',
  initialFocus,
  className,
  label,
}: {
  title: string;
  titleHidden?: boolean;
  /** One sentence describing the consequence; becomes aria-describedby. */
  description?: ReactNode;
  children?: ReactNode;
  footer?: ReactNode;
  onCancel: () => void;
  wide?: boolean;
  busy?: boolean;
  busyNote?: string;
  initialFocus?: RefObject<HTMLElement | null>;
  className?: string;
  label?: string;
}) {
  const ref = useRef<HTMLDialogElement>(null),
    id = useId(),
    titleId = `${id}-t`,
    descId = `${id}-d`;
  const [escapeBlocked, setEscapeBlocked] = useState(false);
  const latest = useRef({ onCancel, busy });
  latest.current = { onCancel, busy };
  useLayoutEffect(() => {
    const d = ref.current;
    if (!d) return;
    const returnTo = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    d.showModal();
    (
      initialFocus?.current ??
      d.querySelector('.mb-dialog__body')?.querySelector<HTMLElement>(focusable) ??
      d.querySelector<HTMLElement>(focusable)
    )?.focus();
    const cancel = (e: Event) => {
      e.preventDefault();
      if (latest.current.busy) setEscapeBlocked(true);
      else latest.current.onCancel();
    };
    d.addEventListener('cancel', cancel);
    return () => {
      d.removeEventListener('cancel', cancel);
      if (d.open) d.close();
      if (returnTo?.isConnected) returnTo.focus();
    };
  }, []); // mount-only: the dialog exists exactly while it is open
  const onKeyDown = (e: React.KeyboardEvent<HTMLDialogElement>) => {
    if (e.key === 'Escape') {
      e.preventDefault();
      if (busy) setEscapeBlocked(true);
      else onCancel();
      return;
    }
    if (e.key !== 'Tab') return;
    const items = [...e.currentTarget.querySelectorAll<HTMLElement>(focusable)].filter(
      (el) => (el.offsetParent !== null || el === document.activeElement) && tabStop(el),
    );
    if (!items.length) return;
    const first = items[0],
      last = items[items.length - 1];
    if (e.shiftKey && document.activeElement === first) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault();
      first.focus();
    }
  };
  return (
    <dialog
      ref={ref}
      className={['mb-dialog', className].filter(Boolean).join(' ')}
      data-wide={wide || undefined}
      aria-labelledby={label ? undefined : titleId}
      aria-label={label}
      aria-describedby={description ? descId : undefined}
      onKeyDown={onKeyDown}
    >
      <h2 id={titleId} className={titleHidden ? 'mb-visually-hidden' : 'mb-dialog__title'}>
        {title}
      </h2>
      <div className="mb-dialog__body">
        {description && (
          <div id={descId} className="mb-dialog__description">
            {description}
          </div>
        )}
        {children}
      </div>
      {busy && escapeBlocked && (
        <p className="mb-dialog__busy" role="status">
          {busyNote}
        </p>
      )}
      {footer && <div className="mb-dialog__footer">{footer}</div>}
    </dialog>
  );
}
