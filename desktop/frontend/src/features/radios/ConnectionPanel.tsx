import React, { useCallback, useId, useState } from 'react';
import type { Profile, Radio } from '../../bridge/types';
import { transportLabel, firmwareLabel, statusText } from '../../app/radios';
import { Button } from '../../ui/Button';
import { FactList } from '../../ui/FactList';
import { Segmented } from '../../ui/Segmented';
import { SlideOut } from '../../ui/SlideOut';
import { waitReason } from '../ActionStatus';
import { ConnectionFields } from './ConnectionFields';
import { addressProblem, connectionOf, kinds, newConnection, withKind, type Connection } from './connection';
import { ConnectionProblem } from './ConnectionProblem';
import { RadioProgress } from './RadioProgress';
import type { RadioActions } from './useRadioActions';

/** What the panel is open for: the connection of a radio in the list, or a saved connection. */
export type PanelTarget = { kind: 'radio'; id: string } | { kind: 'saved'; name: string };
export const panelKey = (t: PanelTarget) => (t.kind === 'radio' ? 'r:' + t.id : 's:' + t.name);

/** Connection settings (docs/ux/03 §4.10). Render it with `key={panelKey(target)}`: its form belongs to one target. */
export function ConnectionPanel({
  target,
  radios,
  saved,
  actions,
  onClose,
}: {
  target: PanelTarget;
  radios: Radio[];
  saved: Profile[];
  actions: RadioActions;
  onClose: () => void;
}) {
  const formId = useId(),
    { op } = actions;
  const name = target.kind === 'radio' ? target.id : target.name,
    radio = target.kind === 'radio' ? radios.find((r) => r.id === name) : undefined;
  const [checked, setChecked] = useState(false),
    [searching, setSearching] = useState(false);
  const [value, setValue] = useState<Connection>(() => {
    if (target.kind === 'radio') return radio ? actions.connectionOfRadio(radio) : newConnection();
    const s = saved.find((p) => p.name === target.name);
    return connectionOf(s?.spec, !!s?.auto);
  });
  const change = useCallback((update: (c: Connection) => Connection) => setValue(update), []);
  const connected = !!radio?.connected;
  const wait = waitReason(op);
  /** Runs `go` when the form is complete, otherwise shows what is missing. */
  const whenComplete = (go: () => void) => {
    setChecked(true);
    if (!addressProblem(value)) go();
  };
  const submit = () =>
    whenComplete(() => {
      if (target.kind === 'saved') actions.save(name, value, onClose);
      else actions.connect(name, value, { onConnected: onClose });
    });
  const error = op.error || radio?.lastError;
  return (
    <SlideOut
      title={target.kind === 'saved' ? `Saved connection ${name}` : `Connection of ${name}`}
      onClose={onClose}
      footer={
        connected && radio ? (
          <>
            <Button disabledReason={wait} onClick={() => actions.save(name, actions.connectionOfRadio(radio))}>
              Save connection
            </Button>
            <Button variant="primary" disabledReason={wait} onClick={() => actions.disconnect(radio)}>
              Disconnect
            </Button>
          </>
        ) : (
          <>
            {target.kind === 'radio' ? (
              <Button disabledReason={wait} onClick={() => whenComplete(() => actions.save(name, value))}>
                Save connection
              </Button>
            ) : (
              <Button onClick={onClose}>Cancel</Button>
            )}
            <Button
              type="submit"
              form={formId}
              variant="primary"
              busy={!!op.pending}
              disabledReason={searching ? 'Wait until the search ends, or stop it.' : undefined}
            >
              {target.kind === 'saved' ? 'Save' : 'Connect'}
            </Button>
          </>
        )
      }
    >
      {connected && radio ? (
        <>
          <FactList
            facts={[
              { label: 'Status', value: statusText(radio) },
              { label: 'Connection', value: transportLabel(radio.spec) },
              { label: 'Firmware', value: firmwareLabel(radio.spec.protocol) },
              { label: 'Reconnects automatically', value: radio.auto ? 'Yes' : 'No' },
            ]}
          />
          <p className="feature-note">Disconnect the radio to change its connection.</p>
        </>
      ) : (
        <form
          id={formId}
          className="feature-form"
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            submit();
          }}
        >
          <Segmented
            legend="Connected by"
            value={value.kind}
            options={kinds}
            onChange={(k) => change((c) => withKind(c, k))}
          />
          <ConnectionFields value={value} onChange={change} checked={checked} onSearching={setSearching} />
        </form>
      )}
      <RadioProgress actions={actions} />
      {error && !op.pending && <ConnectionProblem error={error} retrying={radio?.retrying} />}
    </SlideOut>
  );
}
