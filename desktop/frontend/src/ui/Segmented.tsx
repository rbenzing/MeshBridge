import React, { useId } from 'react';
import { Icon, type IconName } from './Icon';
import './Segmented.css';

/**
 * Segmented control (04 §5.11): 2–4 options inline, a native radio group styled as segments (arrow keys move and
 * select, as for any radio group). The legend can be visually hidden when a row label already names it.
 */
export function Segmented<T extends string>({
  legend,
  hideLegend = false,
  value,
  options,
  onChange,
}: {
  legend: string;
  hideLegend?: boolean;
  value: T;
  options: { value: T; label: string; icon?: IconName }[];
  onChange: (v: T) => void;
}) {
  const name = useId();
  return (
    <fieldset className="mb-segmented">
      <legend className={hideLegend ? 'mb-visually-hidden' : 'mb-segmented__legend'}>{legend}</legend>
      <span className="mb-segmented__track">
        {options.map((o) => (
          <label key={o.value} className="mb-segmented__option">
            <input
              type="radio"
              name={name}
              value={o.value}
              checked={o.value === value}
              onChange={() => onChange(o.value)}
            />
            <span className="mb-segmented__face">
              {o.icon && <Icon name={o.icon} />}
              {o.label}
            </span>
          </label>
        ))}
      </span>
    </fieldset>
  );
}
