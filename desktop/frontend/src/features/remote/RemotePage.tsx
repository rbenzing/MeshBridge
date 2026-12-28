import React, { useCallback } from 'react';
import { api } from '../../bridge/api';
import { remoteError } from '../../bridge/errors';
import { remoteRoles, type Core, type Protocol, type RemoteSession } from '../../bridge/types';
import { useLongOp } from '../../state/useLongOp';
import { Banner } from '../../ui/Banner';
import { Button } from '../../ui/Button';
import { EmptyState } from '../../ui/EmptyState';
import { waitReason } from '../ActionStatus';
import { contactName, roleName } from '../nodes/contacts';
import { useReading } from '../useReading';
import { accessLabels } from './labels';
import { RemoteNode } from './RemoteNode';
import '../features.css';

/**
 * Remote nodes (docs/ux/03 §4.8): saved repeaters, room servers and sensors, administered over the mesh. The page stays
 * mounted while it is hidden, because one request can take minutes.
 */
export function RemotePage({
  radio,
  protocol,
  core,
  selected,
  onSelect,
  onContacts,
}: {
  radio: string;
  protocol: Protocol;
  /** Set while a synchronized MeshCore radio is connected. */
  core?: Core;
  /** Key of the chosen node; the first one until the person chooses. */
  selected: string;
  onSelect: (key: string) => void;
  onContacts: () => void;
}) {
  if (protocol === 'meshtastic')
    return (
      <EmptyState icon="radio-tower" title="Not available for Meshtastic yet">
        MeshBridge can administer repeaters, room servers and sensors of a MeshCore network.
      </EmptyState>
    );
  if (!core)
    return (
      <EmptyState icon="radio-tower" title="Connect a MeshCore radio">
        Other nodes are reached through a connected MeshCore radio that has them in its contacts.
      </EmptyState>
    );
  const nodes = (core.contacts ?? []).filter((c) => remoteRoles.includes(c.role));
  if (!nodes.length)
    return (
      <EmptyState
        icon="radio-tower"
        title="No repeaters, room servers or sensors"
        action={
          <Button variant="primary" onClick={onContacts}>
            Open contacts
          </Button>
        }
      >
        Save one as a contact on this radio first. It then appears here.
      </EmptyState>
    );
  return (
    <RemoteNodes
      key={core.self.key}
      radio={radio}
      identity={core.self.key}
      nodes={nodes}
      node={nodes.find((n) => n.key === selected) ?? nodes[0]}
      onSelect={onSelect}
    />
  );
}

function RemoteNodes({
  radio,
  identity,
  nodes,
  node,
  onSelect,
}: {
  radio: string;
  identity: string;
  nodes: Core['contacts'];
  node: Core['contacts'][number];
  onSelect: (key: string) => void;
}) {
  const op = useLongOp({ format: remoteError, radio });
  const sessions = useReading(
    useCallback(() => api<RemoteSession[] | null>('meshcore/remote/sessions', radio), [radio]),
  );
  const access = (key: string) => sessions.value?.find((s) => s.key === key)?.accessLevel;
  const wait = waitReason(op);
  return (
    <div className="remote">
      <nav aria-label="Remote nodes">
        <ul>
          {nodes.map((n) => {
            const level = access(n.key),
              current = n.key === node.key;
            return (
              <li key={n.key}>
                <button
                  type="button"
                  className="remote__node"
                  aria-current={current || undefined}
                  aria-disabled={(!current && !!wait) || undefined}
                  title={current ? undefined : wait}
                  onClick={() => {
                    if (wait || current) return;
                    op.setError('');
                    onSelect(n.key);
                  }}
                >
                  <span>{contactName(n)}</span>
                  <span>
                    {roleName(n.role)}
                    {level && ` · logged in, ${accessLabels[level] ?? level}`}
                  </span>
                </button>
              </li>
            );
          })}
        </ul>
        {sessions.error && (
          <Banner variant="error" inline title="Logins could not be read">
            {sessions.error}
          </Banner>
        )}
      </nav>
      <RemoteNode
        key={node.key}
        radio={radio}
        identity={identity}
        node={node}
        op={op}
        onSessionChange={sessions.refresh}
      />
    </div>
  );
}
