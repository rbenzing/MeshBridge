import React, { useCallback, type ReactNode } from 'react';
import { api } from '../../bridge/api';
import { nativeBLE, type Port, type Protocol } from '../../bridge/types';
import { Banner } from '../../ui/Banner';
import { Button } from '../../ui/Button';
import { Field } from '../../ui/Field';
import { InfoButton } from '../../ui/InfoButton';
import { Segmented } from '../../ui/Segmented';
import { Select } from '../../ui/Select';
import { Switch } from '../../ui/Switch';
import { TextField } from '../../ui/TextField';
import { TechnicalDetails } from '../TechnicalDetails';
import { useReading } from '../useReading';
import { BluetoothPicker } from './BluetoothPicker';
import { addressProblem, baudRates, firmwareChoices, kinds, portLabel, withKind, type Connection } from './connection';

type FieldsProps = {
  value: Connection;
  onChange: (change: (c: Connection) => Connection) => void;
  /** Show what is missing; not before the user tried to go on. */
  checked: boolean;
};

/** How a radio is reached. Only the fields of the chosen kind are shown; what few people need is under More options. */
export function ConnectionFields({
  value,
  onChange,
  checked,
  onSearching,
  children,
}: FieldsProps & {
  onSearching: (searching: boolean) => void;
  /** More of the form, shown before More options. */
  children?: ReactNode;
}) {
  const set = (part: Partial<Connection>) => onChange((c) => ({ ...c, ...part }));
  const { kind, address } = value,
    problem = checked ? addressProblem(value) : undefined;
  return (
    <>
      <Segmented legend="Connected by" value={kind} options={kinds} onChange={(k) => onChange((c) => withKind(c, k))} />
      {kind === 'serial' && <PortField value={value} onChange={onChange} checked={checked} />}
      {kind === nativeBLE && (
        <>
          <BluetoothPicker
            selected={address}
            onSelect={(r) => set({ address: r.address, protocol: r.protocol })}
            onSearching={onSearching}
          />
          {problem && (
            <Banner variant="error" inline raised title="No radio chosen">
              {problem}
            </Banner>
          )}
        </>
      )}
      {kind === 'tcp' && (
        <Field
          label="Address"
          description="Host name or IP address. Port 4403 is used unless you add another one, as in 192.168.1.20:4403."
          error={problem}
        >
          {(link) => (
            <TextField
              id={link.id}
              describedBy={link.describedBy}
              invalid={link.invalid}
              value={address}
              maxLength={512}
              placeholder="192.168.1.20"
              onChange={(v) => set({ address: v })}
            />
          )}
        </Field>
      )}
      <Field label="Firmware" description={kind === 'tcp' ? 'MeshCore radios connect by USB or Bluetooth.' : undefined}>
        {(link) => (
          <Select
            id={link.id}
            describedBy={link.describedBy}
            value={value.protocol}
            options={firmwareChoices(kind)}
            onChange={(v) => set({ protocol: v as Protocol })}
          />
        )}
      </Field>
      <div className="feature-actions">
        <Switch label="Reconnect automatically" checked={value.auto} onChange={(auto) => set({ auto })} />
        <InfoButton label="Reconnect automatically">
          When the connection is lost, MeshBridge tries again until you disconnect the radio.
        </InfoButton>
      </div>
      {children}
      {kind !== 'tcp' && (
        <details>
          <summary>More options</summary>
          <div className="feature-body">
            {kind === 'serial' && (
              <Field label="Speed" description="Meshtastic and MeshCore use 115200.">
                {(link) => (
                  <Select
                    id={link.id}
                    describedBy={link.describedBy}
                    value={String(value.baud)}
                    options={baudRates.map((b) => ({ value: String(b), label: `${b} baud` }))}
                    onChange={(v) => set({ baud: Number(v) })}
                  />
                )}
              </Field>
            )}
            <Field {...typedAddress[kind]}>
              {(link) => (
                <TextField
                  id={link.id}
                  describedBy={link.describedBy}
                  value={address}
                  maxLength={512}
                  onChange={(v) => set({ address: v })}
                />
              )}
            </Field>
          </div>
        </details>
      )}
    </>
  );
}

const typedAddress = {
  serial: { label: 'Port name', description: 'Only if your port is missing from the list, for example COM5.' },
  [nativeBLE]: { label: 'Bluetooth address', description: 'Only if the search does not find your radio.' },
  simulator: { label: 'Name of the simulated radio', description: 'The same name brings back the same radio.' },
};

/** The USB ports of this computer. Listing them does not open any. */
function PortField({ value, onChange, checked }: FieldsProps) {
  const { address } = value;
  const read = useCallback(async () => {
    const found = (await api<Port[] | null>('devices')) ?? [];
    // With one radio plugged in there is nothing to choose.
    if (found.length === 1)
      onChange((c) => (c.kind === 'serial' && !c.address ? { ...c, address: found[0].address } : c));
    return found;
  }, [onChange]);
  const ports = useReading(read);
  const listed = ports.value ?? [];
  const options = [
    ...(address ? [] : [{ value: '', label: listed.length ? 'Choose a port' : 'No port found' }]),
    ...listed.map((p) => ({ value: p.address, label: portLabel(p) })),
    ...(address && ports.value && !listed.some((p) => p.address === address)
      ? [{ value: address, label: `${address} · not plugged in` }]
      : []),
    ...(address && !ports.value ? [{ value: address, label: address }] : []),
  ];
  return (
    <>
      <Field label="USB port" error={checked ? addressProblem(value) : undefined}>
        {(link) => (
          <Select
            id={link.id}
            describedBy={link.describedBy}
            invalid={link.invalid}
            value={address}
            options={options}
            onChange={(v) => onChange((c) => ({ ...c, address: v }))}
          />
        )}
      </Field>
      <div className="feature-actions">
        <Button size="sm" icon="refresh-cw" busy={ports.loading} onClick={() => void ports.refresh()}>
          Search again
        </Button>
        <InfoButton label="USB port">
          Is your radio missing? Use a cable that carries data, not only power, and install the driver of its USB chip
          (often CP210x or CH340).
        </InfoButton>
      </div>
      {ports.error && (
        <Banner variant="error" inline raised title="The USB ports could not be listed">
          <TechnicalDetails>{ports.error}</TechnicalDetails>
        </Banner>
      )}
    </>
  );
}
