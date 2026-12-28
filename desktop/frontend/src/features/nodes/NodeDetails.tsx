import React, { useCallback } from 'react';
import { api } from '../../bridge/api';
import type { State } from '../../bridge/types';
import { remoteRoles } from '../../bridge/types';
import { seconds, type ObservedNode, type RouteRecord } from '../../observe/contract';
import { Banner } from '../../ui/Banner';
import { Button } from '../../ui/Button';
import { FactList, type Fact } from '../../ui/FactList';
import { InfoButton } from '../../ui/InfoButton';
import { SlideOut } from '../../ui/SlideOut';
import { peopleOf, personConversation } from '../messages/conversations';
import { nameRequestSeconds, requestName } from '../nameRequest';
import { TechnicalDetails } from '../TechnicalDetails';
import { agoText, batteryText, isPlaced, nodeName, positionText, roleText, sourceText } from './observations';
import { Outcome } from './Outcome';
import { Routes } from './Routes';
import type { NodeActions } from './useNodeActions';
import { useObserved } from './useObservations';

const at = (time?: string) => (seconds(time) === undefined ? '' : ` (${new Date(time!).toLocaleString()})`);

/** One node: who it is, what was measured, and where to go from here. */
export function NodeDetails({
  radio,
  state,
  node: n,
  self,
  name,
  actions,
  onClose,
  onMap,
  onReadings,
  onTrace,
  onWrite,
  onContact,
  onAdminister,
  onDelete,
}: {
  radio: string;
  state?: State;
  node: ObservedNode;
  self?: string;
  name: (id: string) => string;
  actions: NodeActions;
  onClose: () => void;
  onMap: () => void;
  onReadings: () => void;
  onTrace: () => void;
  onWrite: (conversation: string) => void;
  onContact: (key: string) => void;
  onAdminister: (key: string) => void;
  onDelete: () => void;
}) {
  const title = nodeName(n),
    own = n.node === self,
    id = n.node.replace(/^!/, '').toLowerCase();
  const person = peopleOf(state, [n]).get(id),
    contact = state?.ready ? state.meshcore?.contacts?.find((c) => c.key.toLowerCase() === id) : undefined;
  const routes = useObserved(
    useCallback(
      () => api<RouteRecord[] | null>(`observe/routes?node=${encodeURIComponent(n.node)}&limit=3`, radio),
      [radio, n.node],
    ),
    5000,
  );
  const fact = (label: string, value?: string): Fact[] => (value === undefined ? [] : [{ label, value }]);
  const measured = (label: string, value: number | undefined, unit: string) =>
    fact(label, value === undefined ? undefined : `${value} ${unit}, measured by this radio`);
  return (
    <SlideOut
      title={title}
      onClose={onClose}
      footer={
        <>
          <Button variant="danger-secondary" disabledReason={actions.wait} onClick={onDelete}>
            Delete what is stored…
          </Button>
          <Button onClick={onClose}>Close</Button>
        </>
      }
    >
      <Outcome actions={actions} />
      <FactList
        facts={[
          { label: id.length > 8 ? 'Key' : 'ID', value: <span className="feature-key">{n.node}</span> },
          ...fact('Type', roleText(n.role)),
          { label: 'Last heard', value: agoText(n.lastHeard) + at(n.lastHeard) },
          ...fact('Hops', n.hops === undefined ? undefined : n.hops ? String(n.hops) : '0, heard directly'),
          ...measured('Signal to noise', n.snr, 'dB'),
          ...measured('Signal strength', n.rssi, 'dBm'),
          ...fact('Battery', n.battery === undefined ? undefined : batteryText(n.battery)),
          ...fact('Voltage', n.voltage === undefined ? undefined : `${n.voltage.toFixed(2)} V`),
          {
            label: 'Location',
            value: isPlaced(n)
              ? `${positionText(n.position)}, ${sourceText[n.position.source]}${at(n.position.observedAt)}`
              : 'Not reported',
          },
        ]}
      />
      <div className="feature-actions">
        {!own && (
          <Button
            variant="primary"
            icon="send"
            disabledReason={
              person?.canReceive
                ? undefined
                : n.role === 'repeater'
                  ? 'This node passes messages on but does not read them.'
                  : 'The radio does not have this node as a contact.'
            }
            onClick={() => onWrite(personConversation(id))}
          >
            Send message
          </Button>
        )}
        <Button
          icon="map-pin"
          disabledReason={isPlaced(n) ? undefined : 'This node has not reported a location.'}
          onClick={onMap}
        >
          Show on map
        </Button>
        <Button icon="activity" onClick={onReadings}>
          Show readings
        </Button>
        {!own && (
          <Button icon="route" onClick={onTrace}>
            Trace route
          </Button>
        )}
        {!own && n.node.startsWith('!') && (
          <span className="feature-row-actions">
            <Button
              icon="refresh-cw"
              disabledReason={self && state?.ready ? actions.wait : 'Connect this radio first.'}
              onClick={() =>
                actions.run(`Asking ${title} for its name and key`, () => requestName(radio, self!, n.node, title), {
                  seconds: nameRequestSeconds,
                })
              }
            >
              Request name and key
            </Button>
            <InfoButton label="names and keys">
              A private message can only be sent when both radios have the key of the other. This sends the name and key
              of your radio to this node and asks for the same.
            </InfoButton>
          </span>
        )}
        {contact && <Button onClick={() => onContact(contact.key)}>Open contact</Button>}
        {contact && remoteRoles.includes(contact.role) && (
          <Button onClick={() => onAdminister(contact.key)}>Administer this node</Button>
        )}
      </div>
      {!!routes.value?.length && (
        <>
          <h3>Last traceroutes</h3>
          <Routes routes={routes.value} name={name} />
        </>
      )}
      {routes.error && (
        <Banner variant="error" inline title="Earlier traceroutes could not be read">
          <TechnicalDetails>{routes.error}</TechnicalDetails>
        </Banner>
      )}
    </SlideOut>
  );
}
