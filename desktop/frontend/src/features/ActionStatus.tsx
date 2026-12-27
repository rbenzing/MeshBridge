import React, { type ReactNode } from 'react';
import { remoteTimeoutSeconds } from '../bridge/errors';
import type { useLongOp } from '../ui';
import { Banner } from '../ui/Banner';
import { Progress } from '../ui/Progress';

/** Every action of a page waits while another one runs; this is the reason shown on its buttons. */
export const waitReason = (op: ReturnType<typeof useLongOp>) =>
  op.pending ? 'Another action is running. Wait until it finishes.' : undefined;

/**
 * What the actions of a panel are doing: progress while one runs, then its result or what went wrong. `unverified`
 * says that a failed write may have reached the radio, which must never read as success nor as "nothing happened".
 */
export function ActionStatus({
  op,
  result,
  unverified = false,
}: {
  op: ReturnType<typeof useLongOp>;
  result?: ReactNode;
  unverified?: boolean;
}) {
  return (
    <>
      {op.pending && (
        <Progress label={op.pending.label} elapsedSeconds={op.elapsed} boundSeconds={remoteTimeoutSeconds} />
      )}
      {op.error && (
        <Banner
          variant={unverified ? 'warning' : 'error'}
          raised
          inline
          title={unverified ? 'Written, unverified' : 'That did not work'}
        >
          {op.error}
          {unverified && ' The radio may or may not have applied the change. Nothing was sent again.'}
        </Banner>
      )}
      {/* Always there, so that screen readers announce a result when it appears. */}
      <p role="status" className="feature-result">
        {!op.pending && !op.error && result}
      </p>
    </>
  );
}
