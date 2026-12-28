import React, { useCallback, useState } from 'react';
import { plainCoreRefusal } from '../../bridge/errors';
import type { Contact, ContactAdmin, Core } from '../../bridge/types';
import { coreRequest } from '../../config/model';
import { adminGate } from '../../config/units/meshcore';
import type { Question } from '../../state/confirmation';
import { useLongOp } from '../../state/useLongOp';
import { Banner } from '../../ui/Banner';
import { Button } from '../../ui/Button';
import { InfoButton } from '../../ui/InfoButton';
import { Table } from '../../ui/Table';
import { ActionStatus, waitReason } from '../ActionStatus';
import { useCoreCapabilities } from '../coreCapabilities';
import { ReadingPanel } from '../ReadingPanel';
import { useReading } from '../useReading';
import { AnnouncePanel } from './AnnouncePanel';
import { ContactDetails } from './ContactDetails';
import { contactName, roleName } from './contacts';

/**
 * The contact list of a MeshCore radio (docs/ux/03 §4.5): new contacts that wait for approval, the saved ones, and the
 * advert that puts this radio on other people's lists.
 */
export function ContactsTab({
  radio,
  core,
  initial,
  onAdminister,
}: {
  radio: string;
  core: Core;
  /** The contact whose details are open at first. */
  initial?: string;
  onAdminister: (key: string) => void;
}) {
  const identity = core.self.key;
  const reading = useReading(useCallback(() => coreRequest(radio)<ContactAdmin>('meshcore/contacts'), [radio]));
  const caps = useCoreCapabilities(radio, identity);
  const op = useLongOp({ format: plainCoreRefusal, radio });
  const [result, setResult] = useState(''),
    [open, setOpen] = useState(initial);
  /** Adverts and contact details need a companion MeshBridge has been checked with. */
  const gate = (offered: 'advert' | 'contacts') =>
    caps.error ?? (caps.value ? adminGate(caps.value, caps.value[offered], 3) : 'Reading what the radio supports…');
  const change = (
    action: 'approve' | 'dismiss' | 'remove',
    contact: Contact,
    doing: string,
    done: string,
    question: Pick<Question, 'title' | 'text' | 'confirm' | 'destructive'>,
    revision = '',
  ) =>
    void op.start(
      `${doing} ${contactName(contact)}`,
      async () => {
        setResult('');
        const body = { action, key: contact.key, revision, identity, confirm: true };
        reading.put(await coreRequest(radio)<ContactAdmin>('meshcore/contacts/set', body));
        if (action === 'remove') setOpen(undefined);
        setResult(`${contactName(contact)} was ${done}.`);
      },
      {
        ...question,
        facts: [
          ['Radio', radio],
          ['Key', contact.key],
        ],
      },
    );
  const blocked = waitReason(op);
  const detailed = reading.value?.saved?.find((c) => c.key === open);
  return (
    <div className="feature-page">
      {caps.error && (
        <Banner variant="error" title="The radio did not say what it supports">
          {caps.error}
        </Banner>
      )}
      <ActionStatus op={op} result={result} />
      <div className="feature-columns">
        <ReadingPanel
          title="New contacts"
          reading={reading}
          actions={
            <InfoButton label="New contacts">
              Radios that announced themselves and wait for your decision. A name can be made up by anyone: compare the
              whole key with the owner before you save a contact you want to trust.
            </InfoButton>
          }
        >
          {({ pending }) =>
            pending?.length ? (
              <ul className="feature-list" aria-label="New contacts">
                {pending.map(({ contact, revision }) => (
                  <li key={contact.key}>
                    <div className="feature-list__head">
                      <h3>{contactName(contact)}</h3>
                      <span className="feature-note">{roleName(contact.role)}</span>
                      <span className="feature-actions">
                        <Button
                          size="sm"
                          variant="primary"
                          disabledReason={blocked}
                          aria-label={`Save ${contactName(contact)}`}
                          onClick={() =>
                            change(
                              'approve',
                              contact,
                              'Saving',
                              'saved',
                              {
                                title: `Save ${contactName(contact)} as a contact?`,
                                text: 'Anyone can use any name. Compare the key with the owner if you want to be sure.',
                                confirm: 'Save contact',
                              },
                              revision,
                            )
                          }
                        >
                          Save
                        </Button>
                        <Button
                          size="sm"
                          disabledReason={blocked}
                          aria-label={`Dismiss ${contactName(contact)}`}
                          onClick={() =>
                            change(
                              'dismiss',
                              contact,
                              'Dismissing',
                              'dismissed',
                              {
                                title: `Dismiss ${contactName(contact)}?`,
                                text: 'It appears again when that radio next announces itself.',
                                confirm: 'Dismiss',
                              },
                              revision,
                            )
                          }
                        >
                          Dismiss
                        </Button>
                      </span>
                    </div>
                    <span className="feature-key">{contact.key}</span>
                  </li>
                ))}
              </ul>
            ) : (
              <p className="feature-note">
                Nobody is waiting. New radios appear here when you approve contacts yourself (Configuration, Privacy
                &amp; contacts).
              </p>
            )
          }
        </ReadingPanel>
        <AnnouncePanel radio={radio} identity={identity} unavailable={gate('advert')} />
      </div>
      {reading.value && (
        <Table
          caption="Saved contacts"
          rows={reading.value.saved ?? []}
          rowKey={(c) => c.key}
          selectedKey={open}
          empty={<p className="feature-note">No contacts are saved on this radio yet.</p>}
          columns={[
            { key: 'name', header: 'Name', rowHeader: true, render: contactName },
            { key: 'type', header: 'Type', render: (c) => roleName(c.role) },
            { key: 'key', header: 'Key', render: (c) => <span className="feature-key">{c.key.slice(0, 12)}…</span> },
            {
              key: 'open',
              header: 'Details',
              align: 'end',
              render: (c) => (
                <Button size="sm" aria-label={`Details of ${contactName(c)}`} onClick={() => setOpen(c.key)}>
                  Details
                </Button>
              ),
            },
          ]}
        />
      )}
      {detailed && (
        <ContactDetails
          key={detailed.key}
          radio={radio}
          identity={identity}
          contact={detailed}
          unavailable={gate('contacts')}
          blocked={blocked}
          onClose={() => setOpen(undefined)}
          onAdminister={onAdminister}
          onRemove={() =>
            change('remove', detailed, 'Removing', 'removed', {
              title: `Remove ${contactName(detailed)}?`,
              text: 'You can no longer send direct messages to this contact until it announces itself again.',
              confirm: 'Remove',
              destructive: true,
            })
          }
        />
      )}
    </div>
  );
}
