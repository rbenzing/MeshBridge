import React, { useEffect, useId, useRef, useState, type ReactNode } from 'react';
import { Icon } from './Icon';
import { useFloating, useOutsidePress } from './useFloating';
import './InfoButton.css';

/**
 * Info button, a toggletip (docs/ux/04-design-system.md §5.25a): a 24 px ⓘ button named "About <label>". Click,
 * Enter or Space toggles a popover with the help text; Esc, a second activation or a click outside closes it. Focus
 * stays on the button. The popover is a polite live region whose content is inserted when it opens, so it is
 * announced. Never the only copy of something needed to use a control (disabled reasons, errors, "Was: …").
 */
export function InfoButton({ label, children }: { label: string; children: ReactNode }) {
  const id = useId(),
    button = useRef<HTMLButtonElement>(null),
    popover = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);
  useFloating(open, button, popover, { align: 'start', gap: 6 });
  useOutsidePress(open, [button, popover], () => setOpen(false));
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        setOpen(false);
      }
    };
    document.addEventListener('keydown', onKey, true);
    return () => document.removeEventListener('keydown', onKey, true);
  }, [open]);
  return (
    <>
      <button
        ref={button}
        type="button"
        className="mb-info-button"
        aria-label={`About ${label}`}
        aria-expanded={open}
        aria-controls={id}
        onClick={() => setOpen((o) => !o)}
      >
        <Icon name="info" />
      </button>
      <div ref={popover} id={id} className="mb-info-popover mb-floating" aria-live="polite" hidden={!open}>
        {open && children}
      </div>
    </>
  );
}
