import React, { useState, type ReactNode } from 'react';
import { firmwareLabel, radioStatus, statusText, transportLabel } from '../../app/radios';
import { nodeID } from '../../bridge/identity';
import { copyText } from '../../bridge/native';
import type { Radio, State } from '../../bridge/types';
import { IconButton } from '../../ui/IconButton';
import { StatusDot } from '../../ui/StatusDot';
import { batteryLevel, type Destination } from './overview';

/** The state of the radio in one row: a value people look for, and what belongs to it in small print below. */
export function StatusStrip({
  radio: r,
  state,
  name,
  heard,
  messages,
  onGo,
}: {
  radio: Radio;
  state?: State;
  /** The name the radio has on the mesh. */
  name?: string;
  heard?: { total: number; recent: number };
  messages?: { unread: number; queued: number };
  onGo: (to: Destination) => void;
}) {
  const live = state?.ready ? state : undefined,
    core = live?.meshcore;
  const id = core ? core.self.key : live?.local ? nodeID(live.local) : undefined;
  const link = (text: string, to: Destination) => (
    <button type="button" className="feature-link" onClick={() => onGo(to)}>
      {text}
    </button>
  );
  return (
    <dl className="overview__strip" aria-label="Status">
      <Cell label="Connection" note={`${transportLabel(r.spec)}${r.auto ? ', reconnects by itself' : ''}`}>
        <StatusDot state={radioStatus(r)} label={statusText(r)} showLabel />
      </Cell>
      <Cell
        label="Radio"
        note={
          <>
            {core
              ? [core.device.model, core.device.firmware].filter(Boolean).join(', ')
              : firmwareLabel(r.spec.protocol)}
            {id && <NodeKey id={id} />}
          </>
        }
      >
        {name || r.id}
      </Cell>
      {r.spec.protocol !== 'raw' && (
        <>
          <Cell label="Battery" note={live && !batteryLevel(live) ? 'The radio has not said yet' : undefined}>
            {(live && batteryLevel(live)) ?? '–'}
          </Cell>
          <Cell label="Nodes heard" note={heard && `${heard.recent} in the last 2 hours`}>
            {heard
              ? link(`${heard.total} ${heard.total === 1 ? 'node' : 'nodes'}`, { page: 'nodes', tab: 'nodes' })
              : '–'}
          </Cell>
          <Cell
            label="Messages"
            note={messages && messages.queued > 0 ? `${messages.queued} in the outbox` : undefined}
          >
            {messages ? link(messages.unread ? `${messages.unread} unread` : 'All read', { page: 'messages' }) : '–'}
          </Cell>
        </>
      )}
    </dl>
  );
}

const Cell = ({ label, note, children }: { label: string; note?: ReactNode; children: ReactNode }) => (
  <div>
    <dt>{label}</dt>
    <dd>{children}</dd>
    {note && <dd className="overview__note">{note}</dd>}
  </div>
);

/** A node ID, or the start of a public key; the button copies the whole of it. */
function NodeKey({ id }: { id: string }) {
  const [copied, setCopied] = useState('');
  return (
    <span className="overview__key">
      <span className="feature-key">{id.length > 12 ? `${id.slice(0, 12)}…` : id}</span>
      <IconButton
        icon="copy"
        size="sm"
        label={id.startsWith('!') ? 'Copy node ID' : 'Copy public key'}
        onClick={() =>
          copyText(id).then(
            () => setCopied('Copied'),
            () => setCopied('Not copied'),
          )
        }
      />
      <span role="status">{copied}</span>
    </span>
  );
}
