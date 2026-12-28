import React, { useCallback, useState } from 'react';
import { api } from '../../bridge/api';
import type { RemoteSetting, RemoteValue } from '../../bridge/types';
import { Banner } from '../../ui/Banner';
import { Button } from '../../ui/Button';
import { Field, type ControlLink } from '../../ui/Field';
import { NumberField } from '../../ui/NumberField';
import { Select } from '../../ui/Select';
import { TextField } from '../../ui/TextField';
import { waitReason } from '../ActionStatus';
import { useReading } from '../useReading';
import { remoteLabel } from './labels';
import type { RemoteTarget } from './RemoteNode';
import { radioParts, remoteValue, splitRadio, valueProblem } from './values';

/**
 * The settings of a remote node, one at a time: each read and each change is a request over the air. The value read is
 * sent along with a change, so one that changed meanwhile is refused.
 */
export function RemoteSettings({ target, role, locked }: { target: RemoteTarget; role: string; locked?: string }) {
  const { op, name, radio, body, onResult } = target;
  const specs = useReading(useCallback(() => api<RemoteSetting[]>('meshcore/remote/settings', radio), [radio]));
  const [chosen, setChosen] = useState(''),
    [read, setRead] = useState<RemoteValue>(),
    [value, setValue] = useState('');
  if (locked) return <p className="feature-note">{locked}</p>;
  if (specs.error)
    return (
      <Banner variant="error" inline title="The list of settings could not be read">
        {specs.error}
      </Banner>
    );
  const offered = (specs.value ?? []).filter((s) => s.roles.includes(role)),
    spec = offered.find((s) => s.name === chosen) ?? offered[0];
  if (!spec) return <p className="feature-note">Reading the list of settings…</p>;
  const { label, help } = remoteLabel(spec.name),
    current = read?.name === spec.name ? read : undefined,
    wait = waitReason(op);
  const put = (v: RemoteValue) => {
    setRead(v);
    setValue(v.value);
  };
  const get = () =>
    void op.start(`Reading “${label}” of ${name}`, async () =>
      put(await api<RemoteValue>('meshcore/remote/get', radio, { ...body, name: spec.name })),
    );
  const apply = (expected: string) => {
    const strand = !!spec.strandRisk;
    void op.start(
      `Changing “${label}” of ${name}`,
      async () => {
        const v = await api<RemoteValue>('meshcore/remote/set', radio, {
          ...body,
          name: spec.name,
          expected,
          value,
          confirm: true,
          ...(strand ? { acceptStrandRisk: true } : {}),
        });
        put(v);
        onResult(
          `“${label}” is now ${remoteValue(v.name, v.value)}, checked on the node.${v.pending ? ' It takes effect when the node restarts.' : ''}`,
        );
      },
      {
        title: `Change “${label}”?`,
        text: strand
          ? 'If the new value does not fit the mesh, nobody can reach the node by radio any more.'
          : 'The new value is sent by radio and checked on the node.',
        facts: [
          ['Node', name],
          ['Now', remoteValue(spec.name, expected)],
          ['New', remoteValue(spec.name, value)],
        ],
        confirm: 'Change',
        typed: strand
          ? {
              identifier: body.key.slice(0, 8),
              warning: 'This can cut the node off',
              consequences: ['Someone then has to go there and set it up again.', 'Go on only if you can do that.'],
            }
          : undefined,
      },
    );
  };
  const problem = current && value !== current.value ? valueProblem(spec, value) : '';
  return (
    <form
      className="feature-form"
      onSubmit={(e) => {
        e.preventDefault();
        if (current) apply(current.value);
      }}
    >
      <Field label="Setting" description={help}>
        {(link) => (
          <Select
            id={link.id}
            describedBy={link.describedBy}
            value={spec.name}
            disabledReason={wait}
            options={offered.map((s) => ({
              value: s.name,
              label: remoteLabel(s.name).label + (s.writable ? '' : ' (read only)'),
            }))}
            onChange={(v) => {
              setChosen(v);
              setRead(undefined);
            }}
          />
        )}
      </Field>
      <div className="feature-actions">
        <Button onClick={get} disabledReason={wait}>
          {current ? 'Read again' : 'Read from the node'}
        </Button>
        {current && <output className="feature-note">On the node: {remoteValue(current.name, current.value)}</output>}
      </div>
      {spec.strandRisk && (
        <Banner variant="warning" inline title="This change can cut the node off">
          The node can only be reached by radio. If the new value does not fit the mesh, someone has to go there.
        </Banner>
      )}
      {current && spec.writable && (
        <>
          <ValueEditor spec={spec} value={value} problem={problem} disabledReason={wait} onChange={setValue} />
          <div className="feature-actions">
            <Button
              type="submit"
              variant="primary"
              disabledReason={wait ?? (value === current.value ? 'Change the value first.' : problem || undefined)}
            >
              Apply to the node…
            </Button>
          </div>
        </>
      )}
    </form>
  );
}

/** The editor that fits the kind of setting. */
function ValueEditor({
  spec,
  value,
  problem,
  disabledReason,
  onChange,
}: {
  spec: RemoteSetting;
  value: string;
  problem: string;
  disabledReason?: string;
  onChange: (v: string) => void;
}) {
  const { options = {}, unit } = remoteLabel(spec.name);
  if (spec.kind === 'radio') {
    const parts = splitRadio(value);
    const change = (i: number, v: string) => onChange(parts.map((p, at) => (at === i ? v : p)).join(','));
    return (
      <div className="remote__parts">
        {radioParts.map((part, i) => (
          <Field
            key={part.label}
            label={'unit' in part ? `${part.label} (${part.unit})` : part.label}
            error={(i === 0 && problem) || undefined}
          >
            {(link) =>
              'options' in part ? (
                <Select
                  id={link.id}
                  value={parts[i]}
                  disabledReason={disabledReason}
                  options={(part.options as readonly string[])
                    .concat((part.options as readonly string[]).includes(parts[i]) ? [] : [parts[i]])
                    .map((v) => ({ value: v, label: v }))}
                  onChange={(v) => change(i, v)}
                />
              ) : (
                <NumberField
                  {...bind(link)}
                  integer={false}
                  step={0.025}
                  value={parts[i]}
                  onChange={(v) => change(i, v)}
                />
              )
            }
          </Field>
        ))}
      </div>
    );
  }
  const choices = spec.kind === 'onoff' ? ['on', 'off'] : spec.options;
  function bind(link: ControlLink) {
    return { id: link.id, describedBy: link.describedBy, invalid: link.invalid, disabledReason };
  }
  return (
    <Field label="New value" error={problem || undefined}>
      {(link) =>
        choices ? (
          <Select
            {...bind(link)}
            value={value}
            options={choices.map((o) => ({ value: o, label: options[o] ?? o }))}
            onChange={onChange}
          />
        ) : spec.kind === 'text' ? (
          <TextField {...bind(link)} maxBytes={spec.max} value={value} onChange={onChange} />
        ) : (
          <NumberField
            {...bind(link)}
            unit={unit}
            integer={spec.kind === 'int'}
            step={spec.step || (spec.kind === 'int' ? 1 : 0.1)}
            min={spec.kind === 'coordinate' ? -(spec.max ?? 0) : spec.zeroAllowed ? 0 : (spec.min ?? 0)}
            max={spec.max}
            value={value}
            onChange={onChange}
          />
        )
      }
    </Field>
  );
}
