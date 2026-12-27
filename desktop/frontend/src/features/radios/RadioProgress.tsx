import React from 'react';
import { Progress } from '../../ui/Progress';
import type { RadioActions } from './useRadioActions';

/** The longest time one attempt to connect takes: Bluetooth, internal/transport/transport.go OpenTimeout. */
const connectSeconds = 20;

/** What an action of the page is doing, then what it did. */
export function RadioProgress({ actions: { op, done } }: { actions: RadioActions }) {
  return (
    <>
      {op.pending && <Progress label={op.pending.label} elapsedSeconds={op.elapsed} boundSeconds={connectSeconds} />}
      {/* Always there, so that screen readers announce a result when it appears. */}
      <p role="status" className="feature-result">
        {!op.pending && !op.error && done}
      </p>
    </>
  );
}
