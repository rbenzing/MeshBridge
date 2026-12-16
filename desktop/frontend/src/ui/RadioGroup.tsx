import React, { useId } from 'react';
import './RadioGroup.css';

export type Choice<T extends string> = { value: T; label: string; description?: string };

/** Radio group (04 §5.11): native radios in a fieldset with a legend, vertical, each with an optional description. */
export function RadioGroup<T extends string>({
  legend,
  value,
  options,
  onChange,
  disabledReason,
}: {
  legend: string;
  value: T;
  options: Choice<T>[];
  onChange: (v: T) => void;
  disabledReason?: string;
}) {
  const name = useId(),
    locked = disabledReason !== undefined,
    reasonId = `${name}-r`;
  return (
    <fieldset className="mb-radio-group" aria-describedby={locked ? reasonId : undefined}>
      <legend className="mb-radio-group__legend">{legend}</legend>
      {locked && (
        <p className="mb-radio-group__reason" id={reasonId}>
          {disabledReason}
        </p>
      )}
      {options.map((o) => (
        <label key={o.value} className="mb-radio" data-locked={locked || undefined}>
          <input
            type="radio"
            name={name}
            value={o.value}
            checked={o.value === value}
            aria-disabled={locked || undefined}
            onClick={(e) => {
              if (locked) e.preventDefault();
            }}
            onChange={() => {
              if (!locked) onChange(o.value);
            }}
            aria-describedby={o.description ? `${name}-${o.value}` : undefined}
          />
          <span className="mb-radio__text">
            <span>{o.label}</span>
            {o.description && (
              <span className="mb-radio__description" id={`${name}-${o.value}`}>
                {o.description}
              </span>
            )}
          </span>
        </label>
      ))}
    </fieldset>
  );
}
