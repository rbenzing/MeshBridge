import React, { useState } from 'react';
import { save } from '../../bridge/native';
import type { Protocol } from '../../bridge/types';
import { useLongOp } from '../../state/useLongOp';
import { Button } from '../../ui/Button';
import { Checkbox } from '../../ui/Checkbox';
import { Field } from '../../ui/Field';
import { InfoButton } from '../../ui/InfoButton';
import { NumberField } from '../../ui/NumberField';
import { Panel } from '../../ui/Panel';
import { SecretField } from '../../ui/SecretField';
import { Select } from '../../ui/Select';
import { ActionStatus, waitReason } from '../ActionStatus';
import { passphraseProblem, plainBackup, type BackupModel } from './backup';

const channelChoices = [
  { value: 'none', label: 'No channels' },
  { value: 'all', label: 'All channels with their keys' },
  { value: 'one', label: 'One channel with its key' },
];

/** Creates an encrypted backup of the settings. Keys and passwords are only part of it when the person says so. */
export function CreateBackup({
  radio,
  protocol,
  model,
  maxChannels,
  offline,
}: {
  radio: string;
  protocol: Protocol;
  model: BackupModel;
  maxChannels: number;
  offline?: string;
}) {
  const op = useLongOp({ format: plainBackup, radio });
  const [passphrase, setPassphrase] = useState(''),
    [secrets, setSecrets] = useState(false),
    [channels, setChannels] = useState('none'),
    [slot, setSlot] = useState('0'),
    [result, setResult] = useState('');
  const core = protocol === 'meshcore',
    slots = Math.min(64, maxChannels);
  const slotProblem =
    core && channels === 'one' && !(/^\d+$/.test(slot) && Number(slot) < slots)
      ? `Enter a channel number from 0 to ${slots - 1}.`
      : undefined;
  /** What goes into the file, and which secrets that includes. */
  const [options, included] = !core
    ? [{ includeSecrets: secrets }, secrets && 'Channel keys, Wi-Fi and MQTT passwords, the Bluetooth PIN']
    : channels === 'all'
      ? [{ allChannels: true }, 'Every channel key']
      : channels === 'one'
        ? [{ channel: Number(slot) }, `The key of channel ${slot}`]
        : [{}, ''];
  const create = () =>
    void op.start(
      'Creating the backup',
      async () => {
        setResult('');
        const backup = await model.create(passphrase, options);
        if (await save('settings-backup', JSON.stringify(backup, null, 2))) {
          setPassphrase('');
          setResult('Backup saved.');
        } else setResult('Nothing was saved.');
      },
      included
        ? {
            title: 'Save secrets in the backup?',
            text: 'Whoever has the file and its passphrase can read them. Keep the two in separate places.',
            facts: [
              ['Radio', radio],
              ['Included', included],
            ],
            confirm: 'Create the backup',
          }
        : undefined,
    );
  return (
    <Panel
      title="Create a backup"
      actions={
        <InfoButton label="Create a backup">
          <p>
            Saves the settings of this radio to an encrypted file, so that you can bring them back later. It fits this
            radio only.
          </p>
          <p>It is not a copy of the whole radio: messages, contacts and the private key are not part of it.</p>
        </InfoButton>
      }
    >
      <form
        className="feature-form feature-body"
        onSubmit={(e) => {
          e.preventDefault();
          create();
        }}
      >
        <Field label="Backup passphrase" description="At least 16 characters. Nobody can open the backup without it.">
          {(link) => (
            <SecretField
              id={link.id}
              describedBy={link.describedBy}
              autoComplete="new-password"
              value={passphrase}
              onChange={setPassphrase}
            />
          )}
        </Field>
        {core ? (
          <Field label="Channels in the backup">
            {(link) => <Select id={link.id} value={channels} options={channelChoices} onChange={setChannels} />}
          </Field>
        ) : (
          <Checkbox
            label="Include keys and passwords"
            description="Channel keys, Wi-Fi and MQTT passwords and the Bluetooth PIN."
            checked={secrets}
            onChange={setSecrets}
          />
        )}
        {core && channels === 'one' && (
          <Field label="Channel number" error={slotProblem}>
            {(link) => (
              <NumberField
                id={link.id}
                describedBy={link.describedBy}
                invalid={link.invalid}
                min={0}
                max={slots - 1}
                value={slot}
                onChange={setSlot}
              />
            )}
          </Field>
        )}
        <div className="feature-actions">
          <Button
            type="submit"
            variant="primary"
            busy={!!op.pending}
            disabledReason={offline ?? waitReason(op) ?? passphraseProblem(passphrase) ?? slotProblem}
          >
            Create backup…
          </Button>
        </div>
        <ActionStatus op={op} result={result} />
      </form>
    </Panel>
  );
}
