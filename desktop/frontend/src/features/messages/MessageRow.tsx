import React from 'react';
import type { ConversationList, RecordItem } from '../../bridge/types';
import { Button } from '../../ui/Button';
import { ContextMenu } from '../../ui/ContextMenu';
import { DeliveryState } from '../../ui/DeliveryState';
import { Menu, type MenuEntry } from '../../ui/Menu';
import { releaseBlocked, shortID, timeText } from './conversations';

const beingSent = ['dispatching', 'submitting'];

/** One message: who and when, the text, how far it came, and what can be done with it. */
export function MessageRow({
  record: r,
  sender,
  conversation,
  onOpen,
  list,
  wait,
  onCopy,
  onReuse,
  onRelease,
  onRequestKey,
  onDelete,
}: {
  record: RecordItem;
  sender: string;
  /** Named where messages of several conversations are mixed; opens it. */
  conversation?: string;
  onOpen: () => void;
  list: ConversationList;
  /** Why no action can start now. */
  wait?: string;
  onCopy: (what: string, value: string) => void;
  /** Puts the text into the message field again. */
  onReuse?: () => void;
  onRelease: () => void;
  /** Given when the message failed because the key of the recipient is missing. */
  onRequestKey?: () => void;
  onDelete: () => void;
}) {
  const queued = r.status === 'queued';
  const items: MenuEntry[] = [
    { id: 'copy', label: 'Copy text', onSelect: () => onCopy('Text', r.text) },
    ...(!r.outgoing && r.sender
      ? [
          {
            id: 'sender',
            label: r.sender.length <= 8 ? 'Copy node ID of the sender' : 'Copy public key of the sender',
            onSelect: () => onCopy('Sender', r.sender!.length <= 8 ? shortID(r.sender!) : r.sender!),
          },
        ]
      : []),
    ...(r.outgoing && onReuse ? [{ id: 'reuse', label: 'Use the text again', onSelect: onReuse }] : []),
    {
      id: 'delete',
      label: queued ? 'Delete from the outbox…' : 'Delete from this computer…',
      destructive: true,
      disabledReason: wait ?? (beingSent.includes(r.status) ? 'This message is being sent.' : undefined),
      onSelect: onDelete,
    },
  ];
  const time = timeText(r.created);
  return (
    <li className="message" data-outgoing={r.outgoing || undefined} data-id={r.id}>
      <ContextMenu items={items} label="This message">
        <div className="message__bubble">
          <div className="message__head">
            {sender && <span className="message__sender">{sender}</span>}
            {conversation !== undefined && (
              <button type="button" className="message__conversation" onClick={onOpen}>
                {conversation}
              </button>
            )}
            <time dateTime={r.created}>{time}</time>
            {r.unread && <span className="message__new">New</span>}
            <Menu items={items} label={`More for the message of ${time}`} align="end" variant="ghost" />
          </div>
          <p className="message__text">{r.text}</p>
          <DeliveryState status={r.status} outgoing={r.outgoing} />
          {onRequestKey && (
            <div className="message__actions">
              <Button
                size="sm"
                disabledReason={wait ?? (list.ready ? undefined : 'Connect this radio first.')}
                onClick={onRequestKey}
              >
                Request name and key
              </Button>
            </div>
          )}
          {queued && (
            <div className="message__actions">
              <Button size="sm" disabledReason={wait ?? releaseBlocked(r, list.target, list.ready)} onClick={onRelease}>
                Release to radio
              </Button>
            </div>
          )}
        </div>
      </ContextMenu>
    </li>
  );
}
