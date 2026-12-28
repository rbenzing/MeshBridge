import React, { type ReactNode } from 'react';
import { connectionProblem } from '../../bridge/errors';
import { Banner } from '../../ui/Banner';
import { TechnicalDetails } from '../TechnicalDetails';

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
  const { title, help, detail } = connectionProblem(error);
  return (
    <Banner variant="error" raised inline title={radio ? `${radio}: ${title}` : title} actions={actions}>
      {help}
      {retrying && ' MeshBridge keeps trying.'}
      {detail && <TechnicalDetails>{detail}</TechnicalDetails>}
    </Banner>
  );
}
