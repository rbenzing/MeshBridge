import React from 'react';
import type { Radio } from '../../bridge/types';
import { Button, type ButtonProps } from '../../ui/Button';
import { waitReason } from '../ActionStatus';
import type { RadioActions } from './useRadioActions';

/** Connects a radio the way it was connected last, or ends its connection and its attempts to connect. */
export function ConnectButton({
  radio: r,
  actions,
  onSettings,
  ...look
}: {
  radio: Radio;
  actions: RadioActions;
  /** Opens the connection settings, for a radio that was never connected and has nothing to connect with yet. */
  onSettings: () => void;
} & Pick<ButtonProps, 'size' | 'variant' | 'aria-label'>) {
  const wait = waitReason(actions.op);
  return r.connected || r.retrying ? (
    <Button {...look} disabledReason={wait} onClick={() => actions.disconnect(r)}>
      Disconnect
    </Button>
  ) : (
    <Button
      {...look}
      disabledReason={wait}
      onClick={() => (r.spec.kind ? actions.connect(r.id, actions.connectionOfRadio(r)) : onSettings())}
    >
      Connect
    </Button>
  );
}
