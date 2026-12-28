import React from 'react';
import { firmwareLabel, transportLabel } from '../../app/radios';
import type { Profile } from '../../bridge/types';
import { Button } from '../../ui/Button';
import { EmptyState } from '../../ui/EmptyState';
import { Panel } from '../../ui/Panel';
import { waitReason } from '../ActionStatus';
import type { RadioActions } from '../radios/useRadioActions';

/** Instead of the Overview of a radio that was never connected: the way to a connection, or back to a saved one. */
export function FirstConnection({
  saved,
  actions,
  onSetup,
}: {
  saved: Profile[];
  actions: RadioActions;
  /** Opens the guided setup for this radio. */
  onSetup: () => void;
}) {
  return (
    <>
      <EmptyState
        icon="radio"
        title="Connect a radio"
        action={
          <Button variant="primary" onClick={onSetup}>
            Connect a radio
          </Button>
        }
      >
        This page shows how your Meshtastic or MeshCore radio is doing, once it is connected.
      </EmptyState>
      {saved.length > 0 && (
        <Panel title="Saved connections">
          <ul className="overview__saved" aria-label="Saved connections">
            {saved.map((p) => (
              <li key={p.name}>
                <span>
                  {p.name}
                  <span className="feature-note">
                    {firmwareLabel(p.spec.protocol)}, {transportLabel(p.spec)}
                  </span>
                </span>
                <Button
                  size="sm"
                  disabledReason={waitReason(actions.op)}
                  aria-label={`Connect ${p.name}`}
                  onClick={() => actions.connectSaved(p)}
                >
                  Connect
                </Button>
              </li>
            ))}
          </ul>
        </Panel>
      )}
    </>
  );
}
