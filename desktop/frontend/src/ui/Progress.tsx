import React from 'react';
import './Progress.css';

/**
 * Progress (04 §5.18). Determinate: label above, percentage text, aria-valuenow/min/max and a value text ("412 of
 * 1 024 KB"). Bounded wait (a long route without progress): an indeterminate bar, the elapsed time and the bound —
 * "Waiting for the radio to restart and reconnect… 34 s (up to 160 s)" — with aria-valuetext and no aria-valuenow.
 */
export function Progress(
  props:
    | { label: string; value: number; max: number; valueText: string }
    | { label: string; elapsedSeconds: number; boundSeconds: number },
) {
  if ('value' in props) {
    const pct = props.max > 0 ? Math.round(Math.min(1, Math.max(0, props.value / props.max)) * 100) : 0;
    return (
      <div className="mb-progress">
        <div className="mb-progress__head">
          <span>{props.label}</span>
          <span className="mb-progress__pct">{pct} %</span>
        </div>
        <div
          className="mb-progress__track"
          role="progressbar"
          aria-label={props.label}
          aria-valuemin={0}
          aria-valuemax={props.max}
          aria-valuenow={props.value}
          aria-valuetext={props.valueText}
        >
          <div className="mb-progress__fill" style={{ width: `${pct}%` }} />
        </div>
        <div className="mb-progress__detail">{props.valueText}</div>
      </div>
    );
  }
  const text = `${props.elapsedSeconds} s (up to ${props.boundSeconds} s)`;
  return (
    <div className="mb-progress" data-indeterminate="">
      <div className="mb-progress__head">
        <span>
          {props.label}… {text}
        </span>
      </div>
      <div
        className="mb-progress__track"
        role="progressbar"
        aria-label={props.label}
        aria-valuetext={`${props.elapsedSeconds} s of up to ${props.boundSeconds} s`}
      >
        <div className="mb-progress__fill" />
      </div>
    </div>
  );
}
