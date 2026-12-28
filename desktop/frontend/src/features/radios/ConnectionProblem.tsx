import React, { type ReactNode } from 'react';
import { connectionProblem } from '../../bridge/errors';
import { ProblemBanner } from '../ProblemBanner';

/** Why a radio is not connected, and what to do about it. */
export function ConnectionProblem({
  error,
  radio,
  retrying = false,
  actions,
}: {
  error: string;
  /** Named in the title where several radios are on screen. */
  radio?: string;
  retrying?: boolean;
  actions?: ReactNode;
}) {
  const problem = connectionProblem(error);
  return (
    <ProblemBanner
      problem={{
        ...problem,
        title: radio ? `${radio}: ${problem.title}` : problem.title,
        help: retrying ? `${problem.help} MeshBridge keeps trying.` : problem.help,
      }}
      actions={actions}
    />
  );
}
