import type { KeyboardEvent } from 'react';

/** Controls that Tab can reach. */
export const focusable = [
  'button:not([disabled])',
  '[href]',
  'input:not([disabled]):not([type=hidden])',
  'select:not([disabled])',
  'textarea:not([disabled])',
  '[tabindex]',
]
  .map((s) => `${s}:not([tabindex="-1"])`)
  .join(',');

/** Keeps Tab and Shift+Tab inside the element that handles the key: after its last control comes the first. */
export function cycleTab(e: KeyboardEvent<HTMLElement>) {
  const box = e.currentTarget;
  // Tab reaches a group of radio buttons once: an unchecked one is skipped when its group has a checked one.
  const tabStop = (el: HTMLElement) =>
    !(el instanceof HTMLInputElement) ||
    el.type !== 'radio' ||
    el.checked ||
    !el.name ||
    !box.querySelector(`input[type=radio][name="${CSS.escape(el.name)}"]:checked`);
  const items = [...box.querySelectorAll<HTMLElement>(focusable)].filter(
    (el) => (el.offsetParent !== null || el === document.activeElement) && tabStop(el),
  );
  const from = e.shiftKey ? items[0] : items[items.length - 1],
    to = e.shiftKey ? items[items.length - 1] : items[0];
  if (!from || document.activeElement !== from) return;
  e.preventDefault();
  to.focus();
}
