import React from 'react';
import type { RecordItem } from '../../bridge/types';
import { Banner } from '../../ui/Banner';
import { Button } from '../../ui/Button';
import { DeliveryState } from '../../ui/DeliveryState';
import { Panel } from '../../ui/Panel';
import { conversationName, senderName, timeText, type Names } from '../messages/conversations';
import { TechnicalDetails } from '../TechnicalDetails';
import type { Destination } from './overview';

/** The newest messages of the radio; each one opens its conversation. */
export function RecentMessages({
  records,
  error,
  names,
  onGo,
}: {
  records?: RecordItem[];
  error: string;
  names: Names;
  onGo: (to: Destination) => void;
}) {
  return (
    <Panel
      title="Latest messages"
      loading={!records && !error}
      actions={
        <Button size="sm" onClick={() => onGo({ page: 'messages' })}>
          Open Messages
        </Button>
      }
    >
      {error && (
        <Banner variant="error" inline title="The messages could not be read">
          <TechnicalDetails>{error}</TechnicalDetails>
        </Banner>
      )}
      {records && !records.length && <p>No messages yet.</p>}
      {!!records?.length && (
        <ul className="overview__messages" aria-label="Latest messages">
          {records.map((r) => {
            const conversation = conversationName(r.conversation, names),
              sender = senderName(r, names);
            return (
              <li key={r.id}>
                <button
                  type="button"
                  onClick={() => onGo({ page: 'messages', write: { conversation: r.conversation } })}
                >
                  <span className="overview__from">
                    {/* In a direct conversation the other person already names it. */}
                    {sender && sender !== conversation ? `${sender} · ${conversation}` : conversation}
                  </span>
                  <time dateTime={r.created}>{timeText(r.created)}</time>
                  <span className="overview__text">{r.text}</span>
                  <DeliveryState status={r.status} outgoing={r.outgoing} />
                </button>
              </li>
            );
          })}
        </ul>
      )}
    </Panel>
  );
}
