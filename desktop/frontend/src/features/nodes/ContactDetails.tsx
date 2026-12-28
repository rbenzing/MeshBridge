import React, { useCallback, useState } from 'react';
import { plainCoreRefusal } from '../../bridge/errors';
import { save } from '../../bridge/native';
import { remoteRoles, type Contact, type ContactDetail } from '../../bridge/types';
import { coreRequest } from '../../config/model';
import type { Question } from '../../state/confirmation';
import { useLongOp } from '../../state/useLongOp';
import { Banner } from '../../ui/Banner';
import { Button } from '../../ui/Button';
import { FactList } from '../../ui/FactList';
import { SlideOut } from '../../ui/SlideOut';
import { ActionStatus, waitReason } from '../ActionStatus';
import { useReading } from '../useReading';
import { cardRoute, contactName, hopCount, roleName } from './contacts';

/** One saved contact: what the radio knows about it and what can be done with it. */
export function ContactDetails({
  radio,
  identity,
  contact,
  unavailable,
  blocked,
  onClose,
  onRemove,
  onAdminister,
}: {
  radio: string;
  identity: string;
  contact: Contact;
  /** Why the radio does not offer routes, sharing and cards. */
  unavailable?: string;
  /** Another action of the page is running. */
  blocked?: string;
  onClose: () => void;
  onRemove: () => void;
  onAdminister: (key: string) => void;
}) {
  const { key } = contact,
    name = contactName(contact);
  const detail = useReading(
    useCallback(
      () => coreRequest(radio)<ContactDetail>('meshcore/contact?key=' + encodeURIComponent(key)),
      [radio, key],
    ),
  );
  const op = useLongOp({ format: plainCoreRefusal, radio }),
    [result, setResult] = useState('');
  const act = (action: 'reset-path' | 'share', label: string, done: string, question: Question) =>
    void op.start(
      label,
      async () => {
        setResult('');
        const body = { identity, key, action, confirm: true };
        detail.put(await coreRequest(radio)<ContactDetail>('meshcore/contact/operation', body));
        setResult(done);
      },
      question,
    );
  const exportCard = () =>
    void op.start('Saving the contact card', async () => {
      setResult('');
      const { advert } = await coreRequest(radio)<{ advert: string }>(cardRoute(identity, key));
      setResult((await save('meshcore-advert', advert + '\n')) ? 'The contact card was saved.' : 'Nothing was saved.');
    });
  const wait = blocked ?? waitReason(op),
    locked = unavailable ?? wait,
    heard = detail.value?.advertPath,
    hops = heard ? hopCount(heard.pathLen) : 0;
  return (
    <SlideOut
      title={name}
      onClose={onClose}
      footer={
        <>
          <Button variant="danger-secondary" disabledReason={wait} onClick={onRemove}>
            Remove contact
          </Button>
          <Button onClick={onClose}>Close</Button>
        </>
      }
    >
      <FactList
        facts={[
          { label: 'Type', value: roleName(contact.role) },
          { label: 'Key', value: <span className="feature-key">{key}</span> },
          ...(contact.lat != null && contact.lon != null
            ? [{ label: 'Position', value: `${contact.lat.toFixed(5)}, ${contact.lon.toFixed(5)}` }]
            : []),
          {
            label: 'Last announcement',
            value: detail.loading
              ? 'Reading…'
              : heard
                ? `${new Date(heard.receivedAt * 1000).toLocaleString()} · ${hops ? `over ${hops} ${hops === 1 ? 'repeater' : 'repeaters'}` : 'heard directly'}`
                : 'None recorded',
          },
        ]}
      />
      {detail.error && (
        <Banner variant="error" inline title="The contact could not be read">
          {detail.error}
        </Banner>
      )}
      {remoteRoles.includes(contact.role) && (
        <div className="feature-actions">
          <Button variant="primary" onClick={() => onAdminister(key)}>
            Administer this node
          </Button>
        </div>
      )}
      <div className="feature-actions">
        <Button
          disabledReason={locked}
          onClick={() =>
            act('reset-path', 'Resetting the route', 'The route was reset.', {
              title: `Reset the route to ${name}?`,
              text: 'The next message goes through the whole mesh until a new route is found.',
              confirm: 'Reset the route',
            })
          }
        >
          Reset route
        </Button>
        <Button
          disabledReason={locked}
          onClick={() =>
            act('share', 'Sharing the contact', 'Sent to radios nearby.', {
              title: `Share ${name}?`,
              text: 'The contact is sent to the radios in direct range.',
              facts: [['Radio', radio]],
              confirm: 'Share',
            })
          }
        >
          Share nearby
        </Button>
        <Button disabledReason={locked} onClick={exportCard}>
          Export contact card…
        </Button>
      </div>
      {unavailable && <p className="feature-note">{unavailable}</p>}
      <ActionStatus op={op} result={result} />
    </SlideOut>
  );
}
