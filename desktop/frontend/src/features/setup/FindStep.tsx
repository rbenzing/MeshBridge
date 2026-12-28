import React, { useState, type ReactNode } from 'react';
import { Button } from '../../ui/Button';
import { Field } from '../../ui/Field';
import { InfoButton } from '../../ui/InfoButton';
import { Switch } from '../../ui/Switch';
import { TextField } from '../../ui/TextField';
import { addressProblem, nameProblem, type Connection } from '../radios/connection';
import { ConnectionFields } from '../radios/ConnectionFields';
import { StepHeading } from './StepHeading';

const hints: Record<Connection['kind'], string> = {
  serial: 'Plug the radio in with a cable that carries data.',
  'ble-native': 'Switch the radio on and keep it close to this computer.',
  tcp: 'The radio shows its address on its screen or in its app.',
  simulator: 'It behaves like a real radio with a few others around it.',
};

/** Which radio it is and what runs on it. "Connect" says what is missing only once it was pressed. */
export function FindStep({
  name,
  onName,
  taken,
  value,
  onChange,
  keep,
  onKeep,
  replaces,
  status,
  busy,
  leave,
  onBack,
  onConnect,
}: {
  name: string;
  /** Only a radio that is not in the list yet can be named. */
  onName?: (name: string) => void;
  taken: readonly string[];
  value: Connection;
  onChange: (change: (c: Connection) => Connection) => void;
  keep: boolean;
  onKeep: (keep: boolean) => void;
  /** Another saved connection has the name of this radio. */
  replaces: boolean;
  status: ReactNode;
  busy: boolean;
  leave: ReactNode;
  onBack: () => void;
  onConnect: () => void;
}) {
  const [checked, setChecked] = useState(false),
    [searching, setSearching] = useState(false);
  const wrongName = onName && nameProblem(name, taken);
  return (
    <form
      className="setup__step feature-form"
      noValidate
      onSubmit={(e) => {
        e.preventDefault();
        setChecked(true);
        if (!busy && !searching && !wrongName && !addressProblem(value)) onConnect();
      }}
    >
      <StepHeading title={value.kind === 'simulator' ? 'Choose a simulated radio' : 'Find your radio'}>
        {hints[value.kind]}
      </StepHeading>
      <ConnectionFields value={value} onChange={onChange} checked={checked} onSearching={setSearching}>
        <div className="feature-actions">
          <Switch label="Save this connection" checked={keep} onChange={onKeep} />
          <InfoButton label="Save this connection">
            Radios you add are gone from the list when MeshBridge closes. A saved connection brings this one back with
            one click.
            {replaces && ' It replaces the saved connection that has this name.'}
          </InfoButton>
        </div>
        {onName && (
          <Field
            label="Name in MeshBridge"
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
                onChange={onName}
              />
            )}
          </Field>
        )}
      </ConnectionFields>
      {status}
      <div className="setup__footer">
        {leave}
        <Button onClick={onBack} disabledReason={busy ? 'Wait until the attempt to connect ends.' : undefined}>
          Back
        </Button>
        <Button
          type="submit"
          variant="primary"
          busy={busy}
          disabledReason={searching ? 'Wait until the search ends, or stop it.' : undefined}
        >
          Connect
        </Button>
      </div>
    </form>
  );
}
