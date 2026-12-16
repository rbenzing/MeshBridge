import React, { forwardRef, useId } from 'react';
import './Checkbox.css';

/**
 * Checkbox (04 §5.11): a native checkbox drawn with CSS, label to the right, the whole row clickable (≥ 24 px). A
 * reason makes it unavailable but focusable (aria-disabled) and is read as its description.
 */
export const Checkbox = forwardRef<
  HTMLInputElement,
  {
    label: string;
    checked: boolean;
    onChange: (checked: boolean) => void;
    description?: string;
    disabledReason?: string;
    describedBy?: string;
    id?: string;
  }
>(function Checkbox({ label, checked, onChange, description, disabledReason, describedBy, id }, ref) {
  const own = useId(),
    descId = `${own}-d`,
    locked = disabledReason !== undefined;
  const note = [description, disabledReason].filter(Boolean).join(' ');
  return (
    <label className="mb-checkbox" data-locked={locked || undefined}>
      <input
        ref={ref}
        id={id}
        type="checkbox"
        checked={checked}
        aria-disabled={locked || undefined}
        aria-describedby={[describedBy, note ? descId : ''].filter(Boolean).join(' ') || undefined}
        onClick={(e) => {
          if (locked) e.preventDefault();
        }}
        onChange={(e) => {
          if (!locked) onChange(e.target.checked);
        }}
      />
      <span className="mb-checkbox__text">
        <span className="mb-checkbox__label">{label}</span>
        {note && (
          <span className="mb-checkbox__description" id={descId}>
            {note}
          </span>
        )}
      </span>
    </label>
  );
});
