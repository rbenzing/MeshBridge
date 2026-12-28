import React from 'react';
import { observationProblem } from '../../bridge/errors';
import { Progress } from '../../ui/Progress';
import { ProblemBanner } from '../ProblemBanner';
import type { NodeActions } from './useNodeActions';

/** The action that is running, or how the last one ended. */
export function Outcome({ actions: { op, result, limit } }: { actions: NodeActions }) {
  return (
    <>
      {op.pending && <Progress label={op.pending.label} elapsedSeconds={op.elapsed} boundSeconds={limit} />}
      {op.error && <ProblemBanner problem={observationProblem(op.error)} />}
      {/* Always there, so that screen readers announce a result when it appears. */}
      <p role="status" className="feature-result">
        {!op.pending && !op.error && result}
      </p>
    </>
  );
}
