import React, { useCallback, useId, useState } from 'react';
import type { Profile, Radio } from '../../bridge/types';
import { transportLabel, firmwareLabel, statusText } from '../../app/radios';
import { Button } from '../../ui/Button';
import { FactList } from '../../ui/FactList';
import { Field } from '../../ui/Field';
import { InfoButton } from '../../ui/InfoButton';
import { SlideOut } from '../../ui/SlideOut';
import { Switch } from '../../ui/Switch';
import { TextField } from '../../ui/TextField';
import { waitReason } from '../ActionStatus';
import { ConnectionFields } from './ConnectionFields';
import { addressProblem, connectionOf, nameProblem, newConnection, suggestName, type Connection } from './connection';
import { ConnectionProblem } from './ConnectionProblem';
import { RadioProgress } from './RadioProgress';
import type { RadioActions } from './useRadioActions';

/** What the panel is open for: a new radio, the connection of one in the list, or a saved connection. */
export type PanelTarget = { kind: 'add' } | { kind: 'radio'; id: string } | { kind: 'saved'; name: string };
export const panelKey = (t: PanelTarget) =>
  t.kind === 'add' ? 'add' : t.kind === 'radio' ? 'r:' + t.id : 's:' + t.name;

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
  const names = radios.map((r) => r.id);
  const [name, setName] = useState(() =>
      target.kind === 'add' ? suggestName(names) : target.kind === 'radio' ? target.id : target.name,
    ),
    [added, setAdded] = useState(false),
    [keep, setKeep] = useState(true),
    [checked, setChecked] = useState(false),
    [searching, setSearching] = useState(false);
  // A radio added here stays in the list when its connection fails; the panel then goes on with that radio.
  const radio = target.kind === 'radio' || added ? radios.find((r) => r.id === name) : undefined;
  const [value, setValue] = useState<Connection>(() => {
    if (target.kind === 'add') return newConnection();
    if (target.kind === 'radio') return radio ? actions.connectionOfRadio(radio) : newConnection();
    const s = saved.find((p) => p.name === target.name);
    return connectionOf(s?.spec, !!s?.auto);
  });
  const change = useCallback((update: (c: Connection) => Connection) => setValue(update), []);
  const adding = target.kind === 'add',
    connected = !!radio?.connected,
    wrongName = adding && !added ? nameProblem(name, names) : undefined;
  const wait = waitReason(op);
  /** Runs `go` when the form is complete, otherwise shows what is missing. */
  const whenComplete = (go: () => void) => {
    setChecked(true);
    if (!wrongName && !addressProblem(value)) go();
  };
  const submit = () =>
    whenComplete(() => {
      if (target.kind === 'saved') actions.save(name, value, onClose);
      else
        actions.connect(name, value, {
          add: adding && !added,
          save: adding && keep,
          select: adding,
          onAdded: () => setAdded(true),
          onConnected: onClose,
        });
    });
  const error = op.error || radio?.lastError;
  return (
    <SlideOut
      title={adding ? 'Add radio' : target.kind === 'saved' ? `Saved connection ${name}` : `Connection of ${name}`}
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
          {adding && (
            <Field
              label="Name"
              description="Its message history is kept under this name."
              error={checked ? wrongName : undefined}
            >
              {(link) => (
                <TextField
                  id={link.id}
                  describedBy={link.describedBy}
                  invalid={link.invalid}
                  value={name}
                  maxLength={40}
                  disabledReason={added ? 'The radio is in the list with this name.' : undefined}
                  onChange={setName}
                />
              )}
            </Field>
          )}
          <ConnectionFields value={value} onChange={change} checked={checked} onSearching={setSearching}>
            {adding && (
              <div className="feature-actions">
                <Switch label="Save this connection" checked={keep} onChange={setKeep} />
                <InfoButton label="Save this connection">
                  Radios you add are gone from the list when MeshBridge closes. A saved connection brings this one back
                  with one click.
                  {saved.some((p) => p.name === name) && ' It replaces the saved connection that has this name.'}
                </InfoButton>
              </div>
            )}
          </ConnectionFields>
        </form>
      )}
      <RadioProgress actions={actions} />
      {error && !op.pending && <ConnectionProblem error={error} retrying={radio?.retrying} />}
    </SlideOut>
  );
}
