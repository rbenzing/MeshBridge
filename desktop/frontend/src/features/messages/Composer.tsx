import React, { useEffect, useRef, useState } from 'react';
import { clearIfUnchanged } from '../../app/composer';
import { api } from '../../bridge/api';
import type { ConversationList, RecordItem } from '../../bridge/types';
import { coreRequest } from '../../config/model';
import { utf8Bytes } from '../../config/validate';
import type { useLongOp } from '../../ui';
import { Button } from '../../ui/Button';
import { InfoButton } from '../../ui/InfoButton';
import { Select } from '../../ui/Select';
import { SplitButton } from '../../ui/SplitButton';
import { TextField } from '../../ui/TextField';
import {
  channelName,
  composerFor,
  conversationName,
  draftTo,
  replyChannel,
  textLimit,
  type Names,
} from './conversations';

/** The text field of a conversation. It sends when the radio is ready and saves to the outbox when it is not. */
export function Composer({
  radio,
  conversation,
  list: { target, ready },
  names,
  ownName,
  records,
  text,
  onText,
  focus,
  onSent,
  op,
}: {
  radio: string;
  conversation: string;
  list: ConversationList;
  names: Names;
  ownName?: string;
  records: RecordItem[];
  text: string;
  onText: (change: (text: string) => string) => void;
  /** Ready to type when the conversation was opened to write. */
  focus: boolean;
  onSent: () => Promise<void>;
  op: ReturnType<typeof useLongOp>;
}) {
  const field = useRef<HTMLInputElement>(null),
    [chosenChannel, setChosenChannel] = useState<number>();
  useEffect(() => {
    if (focus) field.current?.focus();
  }, [focus]);
  const { mode, blocked } = composerFor({ conversation, target, ready, names });
  const limit = textLimit(target.protocol, conversation, ownName),
    size = utf8Bytes(text);
  const notReady =
    blocked ?? (!text.trim() ? 'Write a message first.' : size > limit ? 'The message is too long.' : undefined);
  // A direct Meshtastic message goes over a channel that both sides need; there is only a choice with several.
  const direct = conversation.startsWith('node:') && names.channels.length > 1,
    overChannel = chosenChannel ?? replyChannel(records, names);

  const submit = (to: 'send' | 'outbox') => {
    const draft = draftTo(target.protocol, conversation, text, overChannel);
    if (notReady || op.pending || !draft) return;
    void op.start(to === 'send' ? 'Sending a message' : 'Saving a message to the outbox', async () => {
      try {
        if (to === 'outbox') await api('history/queue', radio, { target, ...draft });
        else if (target.protocol === 'meshcore')
          await coreRequest(radio)('meshcore/chat', { peer: draft.peer, channel: draft.channel, text });
        else await api('chat', radio, { to: draft.to, channel: draft.channel, text });
        onText(clearIfUnchanged(text));
      } finally {
        await onSent(); // a message that failed is in the conversation too
      }
    });
  };
  const name = conversationName(conversation, names);
  return (
    <div className="messages__composer">
      {blocked && <p className="feature-note">{blocked}</p>}
      {!blocked && mode === 'outbox' && (
        <p className="feature-note messages__outbox">
          Not connected: the message is kept in the outbox until you release it.
          <InfoButton label="the outbox">
            Messages in the outbox are never sent by themselves. Connect the same radio, then choose “Release to radio”
            on the message.
          </InfoButton>
        </p>
      )}
      <div className="messages__write">
        <label className="mb-visually-hidden" htmlFor="message-text">
          Message
        </label>
        <TextField
          ref={field}
          id="message-text"
          placeholder={`Message to ${name}`}
          autoComplete="off"
          maxBytes={limit}
          disabledReason={blocked}
          value={text}
          onChange={(v) => {
            onText(() => v);
            if (op.error) op.setError('');
          }}
          onKeyDown={(e) => {
            if (e.key !== 'Enter' || e.nativeEvent.isComposing) return;
            e.preventDefault();
            submit(mode);
          }}
        />
        {direct && (
          <>
            <label className="mb-visually-hidden" htmlFor="message-channel">
              Send over
            </label>
            <Select
              id="message-channel"
              value={String(overChannel)}
              onChange={(v) => setChosenChannel(Number(v))}
              options={names.channels.map((c) => ({
                value: String(c.index),
                label: `Over ${channelName(c.index, names)}`,
              }))}
            />
            <InfoButton label="the channel">
              A direct message travels over a channel that the other radio needs to have as well. MeshBridge suggests
              the one it used last.
            </InfoButton>
          </>
        )}
        {mode === 'send' ? (
          <SplitButton
            label="Send"
            menuLabel="Other ways to send"
            busy={!!op.pending}
            disabledReason={notReady}
            onClick={() => submit('send')}
            items={[
              {
                id: 'outbox',
                label: 'Save to outbox instead',
                disabledReason: notReady,
                onSelect: () => submit('outbox'),
              },
            ]}
          />
        ) : (
          <Button variant="primary" busy={!!op.pending} disabledReason={notReady} onClick={() => submit('outbox')}>
            Save to outbox
          </Button>
        )}
      </div>
    </div>
  );
}
