import React, { useState } from 'react';
import { api } from '../../bridge/api';
import type { PasswordKind } from '../../bridge/types';
import { Button } from '../../ui/Button';
import { Field } from '../../ui/Field';
import { SecretField } from '../../ui/SecretField';
import { Select } from '../../ui/Select';
import { waitReason } from '../ActionStatus';
import type { RemoteTarget } from './RemoteNode';
import { passwordProblem } from './values';

const kinds: { value: PasswordKind; label: string; help: string }[] = [
  { value: 'admin', label: 'Admin password', help: 'Whoever has it can change everything on this node.' },
  { value: 'guest', label: 'Guest password', help: 'For people who may use the node but not change it.' },
  {
    value: 'read-only',
    label: 'Read-only password',
    help: 'For people who may only look. Leave it empty to switch this kind of login off.',
  },
];

/** Sets the passwords of a remote node. They are sent once and can be neither read back nor shown. */
export function RemoteAccess({ target, role, locked }: { target: RemoteTarget; role: string; locked?: string }) {
  const { op, name, radio, body, onResult } = target;
  const [chosen, setChosen] = useState<string>('guest'),
    [password, setPassword] = useState('');
  if (locked) return <p className="feature-note">{locked}</p>;
  // Room servers have no read-only password (internal/protocol/meshcore/remote.go passwordKinds).
  const offered = kinds.filter((k) => role !== 'room' || k.value !== 'read-only'),
    kind = offered.find((k) => k.value === chosen) ?? offered[0],
    problem = passwordProblem(kind.value, password),
    wait = waitReason(op);
  const submit = () => {
    const request = { ...body, kind: kind.value, password, confirm: true };
    setPassword('');
    void op.start(
      `Setting the ${kind.label.toLowerCase()} of ${name}`,
      async () => {
        await api('meshcore/remote/password', radio, request);
        onResult(`The ${kind.label.toLowerCase()} was set.`);
      },
      password
        ? {
            title: `Set a new ${kind.label.toLowerCase()}?`,
            text: 'It is sent once by radio. MeshBridge does not keep it, so write it down.',
            facts: [['Node', name]],
            confirm: 'Set password',
          }
        : {
            title: 'Switch read-only logins off?',
            text: 'Nobody can log in with the read-only password until a new one is set.',
            facts: [['Node', name]],
            confirm: 'Switch off',
          },
    );
  };
  return (
    <form
      className="feature-form"
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
    >
      <Field label="Password to set" description={kind.help}>
        {(link) => (
          <Select
            id={link.id}
            describedBy={link.describedBy}
            value={kind.value}
            options={offered}
            disabledReason={wait}
            onChange={setChosen}
          />
        )}
      </Field>
      <Field label="New password" error={password ? problem || undefined : undefined}>
        {(link) => (
          <SecretField
            id={link.id}
            describedBy={link.describedBy}
            invalid={link.invalid}
            autoComplete="new-password"
            value={password}
            onChange={setPassword}
          />
        )}
      </Field>
      <div className="feature-actions">
        <Button type="submit" variant="primary" disabledReason={wait ?? (problem || undefined)}>
          Set password…
        </Button>
      </div>
    </form>
  );
}
