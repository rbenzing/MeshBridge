import React, { forwardRef, useId } from 'react';
import './Switch.css';

/**
 * Switch (04 §5.12): role="switch" with aria-checked; Space toggles. In settings rows it takes effect on Apply and
 * is named by the row label (pass its `id`); standalone it renders its own label. No "On/Off" text is drawn.
 */
export const Switch = forwardRef<
  HTMLButtonElement,
  {
    checked: boolean;
    onChange: (checked: boolean) => void;
    label?: string;
    id?: string;
    describedBy?: string;
    disabledReason?: string;
  }
>(function Switch({ checked, onChange, label, id, describedBy, disabledReason }, ref) {
  const own = useId(),
    switchId = id ?? own,
    locked = disabledReason !== undefined;
  const control = (
    <button
      ref={ref}
      id={switchId}
      type="button"
      role="switch"
      className="mb-switch"
      aria-checked={checked}
      aria-describedby={describedBy}
      aria-disabled={locked || undefined}
      onClick={() => {
        if (!locked) onChange(!checked);
      }}
    >
      <span className="mb-switch__thumb" />
    </button>
  );
  return label ? (
    <span className="mb-switch-field">
      {control}
      <label htmlFor={switchId}>{label}</label>
    </span>
  ) : (
    control
  );
});
