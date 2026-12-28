import React, { type ReactNode } from 'react';
import type { Problem } from '../bridge/errors';
import { Banner } from '../ui/Banner';
import { TechnicalDetails } from './TechnicalDetails';

/** What went wrong and what to do about it; the original text only when MeshBridge has no words for it. */
export function ProblemBanner({ problem, actions }: { problem: Problem; actions?: ReactNode }) {
  return (
    <Banner variant="error" raised inline title={problem.title} actions={actions}>
      {problem.help}
      {problem.detail && <TechnicalDetails>{problem.detail}</TechnicalDetails>}
    </Banner>
  );
}
