import React from 'react';
import { Icon } from './Icon';
import './Stepper.css';

export type Step = { id: string; title: string; state: 'done' | 'current' | 'upcoming' | 'blocked' };

/**
 * Stepper (04 §5.27): an ordered step list (aria-current="step"); completed steps are buttons that return to them.
 * Below 1024 px only the compact line "Step 2 of 5 · Find your radio" shows.
 */
export function Stepper({
  steps,
  onSelect,
  label = 'Setup steps',
}: {
  steps: Step[];
  onSelect?: (id: string) => void;
  label?: string;
}) {
  const at = steps.findIndex((s) => s.state === 'current');
  return (
    <div className="mb-stepper">
      <ol aria-label={label} className="mb-stepper__list">
        {steps.map((s, i) => {
          const mark = (
            <span className="mb-stepper__mark" aria-hidden="true">
              {s.state === 'done' ? <Icon name="check" /> : i + 1}
            </span>
          );
          const text = (
            <span className="mb-stepper__title">
              {s.title}
              {s.state === 'done' && <span className="mb-visually-hidden">, done</span>}
              {s.state === 'blocked' && <span className="mb-stepper__note">Not available</span>}
            </span>
          );
          return (
            <li
              key={s.id}
              className="mb-stepper__step"
              data-state={s.state}
              aria-current={s.state === 'current' ? 'step' : undefined}
            >
              {s.state === 'done' && onSelect ? (
                <button type="button" className="mb-stepper__button" onClick={() => onSelect(s.id)}>
                  {mark}
                  {text}
                </button>
              ) : (
                <span className="mb-stepper__button">
                  {mark}
                  {text}
                </span>
              )}
            </li>
          );
        })}
      </ol>
      {at >= 0 && (
        <p className="mb-stepper__compact">
          Step {at + 1} of {steps.length} · {steps[at].title}
        </p>
      )}
    </div>
  );
}
