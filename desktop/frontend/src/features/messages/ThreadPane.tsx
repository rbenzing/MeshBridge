import React, { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { api, message } from '../../bridge/api';
import { needsRecipientKey } from '../../bridge/delivery';
import { messageProblem } from '../../bridge/errors';
import { copyText, save } from '../../bridge/native';
import type { ConversationList, History, RecordItem } from '../../bridge/types';
import type { LongOp } from '../../state/useLongOp';
import { usePoll } from '../../state/usePoll';
import { Banner } from '../../ui/Banner';
import { Button } from '../../ui/Button';
import { EmptyState } from '../../ui/EmptyState';
import { Menu } from '../../ui/Menu';
import { waitReason } from '../ActionStatus';
import { requestName } from '../nameRequest';
import { ProblemBanner } from '../ProblemBanner';
import { TechnicalDetails } from '../TechnicalDetails';
import { Composer } from './Composer';
import { conversationID, conversationName, senderName, type Names } from './conversations';
import { MessageRow } from './MessageRow';
import { historyRoute, idsPerRequest, markAllRead, withNewest, withOlder, without, type Thread } from './thread';

/** The messages of one view: a conversation with its text field, all messages, or the results of a search. */
export function ThreadPane({
  radio,
  view,
  list,
  names,
  ownName,
  text,
  onText,
  focusText,
  onOpen,
  onChanged,
  op,
}: {
  radio: string;
  view: { conversation: string; query: string; earlier: boolean };
  list: ConversationList;
  names: Names;
  /** The name a MeshCore radio puts in front of channel messages. */
  ownName?: string;
  /** The unsent text of this conversation. */
  text: string;
  onText: (change: (text: string) => string) => void;
  focusText: boolean;
  onOpen: (conversation: string) => void;
  /** Something changed that the conversation list shows. */
  onChanged: () => Promise<void>;
  op: LongOp;
}) {
  const [thread, setThread] = useState<Thread>(),
    [error, setError] = useState(''),
    [note, setNote] = useState(''),
    [answer, setAnswer] = useState(''),
    [loading, setLoading] = useState(false);
  const latest = useRef(0),
    route = historyRoute(view);
  const refresh = useCallback(async () => {
    const id = ++latest.current;
    try {
      const page = await api<History>(route, radio);
      if (id !== latest.current) return;
      setThread((t) => withNewest(t, page));
      setError('');
    } catch (e) {
      if (id === latest.current) setError(message(e));
    }
  }, [route, radio]);
  usePoll(refresh, 1500);
  const changed = useCallback(async () => {
    await Promise.all([refresh(), onChanged()]);
  }, [refresh, onChanged]);

  const loadOlder = async () => {
    if (!thread) return;
    setLoading(true);
    try {
      const page = await api<History>(historyRoute(view, { before: thread.next }), radio);
      setThread((t) => t && withOlder(t, page));
    } catch (e) {
      setError(message(e));
    } finally {
      setLoading(false);
    }
  };

  const rows = thread ? [...thread.records].reverse() : [];
  const scroller = useScroll(rows);
  const announced = useAnnouncement(thread?.records[0], names, scroller.atEnd);
  const unread = list.conversations.find((c) => c.conversation === view.conversation)?.unread ?? 0,
    loadedUnread = thread?.records.filter((r) => r.unread).length ?? 0;
  useReadMarks({
    scroller: scroller.ref,
    radio,
    records: thread?.records ?? [],
    whole: !!view.conversation && !view.query,
    markOlder:
      thread?.next && loadedUnread && unread > loadedUnread
        ? () => markAllRead((r, body) => api(r, radio, body), view)
        : undefined,
    onMarked: changed,
    onError: setError,
  });

  const { conversation, query } = view;
  const title = query
    ? `Messages with “${query}”`
    : conversation
      ? conversationName(conversation, names)
      : 'All messages';
  const id = conversation && conversationID(conversation, names);
  /** Runs a menu command that finishes at once; its result or its error is shown under the title. */
  const quick = (task: () => Promise<string>) => {
    setNote('');
    task().then(setNote, (e) => setError(message(e)));
  };
  const wait = waitReason(op);
  // The key is asked for at the newest own message only; older ones failed for the same reason.
  const lastSent = conversation.startsWith('node:') ? thread?.records.find((r) => r.outgoing) : undefined,
    keyless = lastSent && needsRecipientKey(lastSent.status) ? lastSent.id : undefined;
  const requestKey = () => {
    const node = '!' + conversation.slice('node:'.length),
      name = conversationName(conversation, names);
    setAnswer('');
    void op.start(`Asking ${name} for its name and key`, async () =>
      setAnswer(await requestName(radio, '!' + list.target.identity, node, name)),
    );
  };
  return (
    <section className="messages__pane mb-surface" aria-labelledby="messages-title">
      <header className="messages__head">
        <h2 id="messages-title">{title}</h2>
        {id && <span className="messages__id">{id}</span>}
        <span className="messages__note" role="status">
          {note}
        </span>
        <Menu
          label="More for these messages"
          align="end"
          variant="ghost"
          items={[
            {
              id: 'read',
              label: 'Mark all as read',
              onSelect: () =>
                quick(async () => {
                  await markAllRead((r, body) => api(r, radio, body), view);
                  await changed();
                  return 'All are marked as read.';
                }),
            },
            {
              id: 'export',
              label: 'Export the messages shown here…',
              disabledReason: rows.length ? undefined : 'There are no messages to export.',
              onSelect: () =>
                quick(async () =>
                  (await save('history', JSON.stringify(thread?.records ?? [], null, 2)))
                    ? 'The messages are exported.'
                    : 'Nothing was exported.',
                ),
            },
          ]}
        />
      </header>
      {error && (
        <Banner variant="error" raised inline title="That did not work">
          <TechnicalDetails>{error}</TechnicalDetails>
        </Banner>
      )}
      <div className="messages__scroll" ref={scroller.ref} onScroll={scroller.onScroll}>
        {thread && !!thread.next && (
          <div className="messages__older">
            <Button size="sm" busy={loading} onClick={() => void loadOlder()}>
              Load older messages
            </Button>
          </div>
        )}
        {thread && !rows.length && (
          <EmptyState icon={query ? 'search' : 'message-square'} title={query ? 'Nothing found' : 'No messages yet'}>
            {query
              ? 'No message has this text or delivery state.'
              : conversation
                ? 'Write the first one below.'
                : 'Choose “New message” to write the first one.'}
          </EmptyState>
        )}
        <ol className="messages__rows" aria-label={title}>
          {rows.map((r) => (
            <MessageRow
              key={r.id}
              record={r}
              sender={senderName(r, names)}
              conversation={conversation ? undefined : conversationName(r.conversation, names)}
              onOpen={() => onOpen(r.conversation)}
              list={list}
              wait={wait}
              onCopy={(what, value) => quick(() => copyText(value).then(() => `${what} copied.`))}
              onReuse={
                conversation
                  ? () => {
                      onText(() => r.text);
                      setNote('The text is in the message field again.');
                    }
                  : undefined
              }
              onRelease={() =>
                void op.start(
                  'Sending a message from the outbox',
                  () =>
                    api('history/dispatch', radio, { id: r.id }).then(changed, (e) =>
                      changed().then(() => Promise.reject(e)),
                    ),
                  {
                    title: 'Send this message now?',
                    text: 'It is sent once, with the channel settings the radio has now.',
                    facts: [
                      ['Radio', radio],
                      ['To', conversationName(r.conversation, names)],
                    ],
                    confirm: 'Send now',
                  },
                )
              }
              onRequestKey={r.id === keyless ? requestKey : undefined}
              onDelete={() =>
                void op.start(
                  'Deleting a message',
                  async () => {
                    await api('history/delete', radio, { id: r.id });
                    setThread((t) => t && without(t, r.id));
                    await changed();
                  },
                  {
                    title: 'Delete this message?',
                    text:
                      r.status === 'queued'
                        ? 'It is removed from the outbox and was not sent.'
                        : 'It is deleted on this computer only. A message that was sent cannot be taken back.',
                    confirm: 'Delete',
                    destructive: true,
                  },
                )
              }
            />
          ))}
        </ol>
      </div>
      <p className="mb-visually-hidden" role="status">
        {announced}
      </p>
      <div role="status">
        {answer && !op.error && (
          <div className="messages__problem">
            <Banner variant="info" inline title="Name and key" onDismiss={() => setAnswer('')}>
              {answer}
            </Banner>
          </div>
        )}
      </div>
      {op.error && (
        <div className="messages__problem">
          <ProblemBanner problem={messageProblem(op.error)} />
        </div>
      )}
      {conversation && !query ? (
        <Composer
          radio={radio}
          conversation={conversation}
          list={list}
          names={names}
          ownName={ownName}
          records={thread?.records ?? []}
          text={text}
          onText={onText}
          focus={focusText}
          onSent={() => {
            scroller.toEnd();
            return changed();
          }}
          op={op}
        />
      ) : (
        <p className="messages__hint">Open a conversation to answer.</p>
      )}
    </section>
  );
}

/**
 * Keeps the newest message in sight while the reader is at the end, and the message being read in place when older ones
 * are added above it.
 */
function useScroll(rows: RecordItem[]) {
  const ref = useRef<HTMLDivElement>(null),
    atEnd = useRef(true),
    before = useRef({ first: '', height: 0, top: 0 });
  const isAtEnd = (e: HTMLElement) => e.scrollHeight - e.scrollTop - e.clientHeight < 24;
  const onScroll = () => {
    const e = ref.current;
    if (!e) return;
    atEnd.current = isAtEnd(e);
    before.current.top = e.scrollTop;
  };
  const first = rows[0]?.id ?? '';
  useLayoutEffect(() => {
    const e = ref.current;
    if (!e) return;
    // The browser reports scrolling a little later, so a reader who has just scrolled up may not be known yet.
    if (e.scrollTop < before.current.top && !isAtEnd(e)) atEnd.current = false;
    if (atEnd.current) e.scrollTop = e.scrollHeight;
    else if (before.current.first !== first) e.scrollTop += e.scrollHeight - before.current.height;
    before.current = { first, height: e.scrollHeight, top: e.scrollTop };
  }, [rows, first]);
  const toEnd = () => {
    atEnd.current = true;
  };
  return { ref, onScroll, atEnd, toEnd };
}

/** Names the sender of a message that arrives while the reader is at the end (docs/ux/04 §5.15). */
function useAnnouncement(newest: RecordItem | undefined, names: Names, atEnd: React.RefObject<boolean>) {
  const [text, setText] = useState(''),
    last = useRef<string>();
  useEffect(() => {
    if (!newest) return;
    const isNew = last.current !== undefined && last.current !== newest.id;
    last.current = newest.id;
    if (!isNew || newest.outgoing || !atEnd.current) return;
    const from = senderName(newest, names);
    setText(`New message${from ? ` from ${from}` : ''}: ${newest.text}`);
  }, [newest, names, atEnd]);
  return text;
}

/**
 * Marks messages as read that were in sight for a second in the focused window. In a conversation (`whole`) that goes for
 * everything above them too, so that nobody has to scroll through a long one. `markOlder` marks what is not loaded; it is
 * given when there is something.
 */
function useReadMarks({
  scroller,
  radio,
  records,
  whole,
  markOlder,
  onMarked,
  onError,
}: {
  scroller: React.RefObject<HTMLDivElement | null>;
  radio: string;
  records: RecordItem[];
  whole: boolean;
  markOlder?: () => Promise<void>;
  onMarked: () => Promise<void>;
  onError: (error: string) => void;
}) {
  const look = useRef<(seen: Set<string>) => Set<string>>(() => new Set()),
    asking = useRef(false);
  look.current = (seen) => {
    const box = scroller.current?.getBoundingClientRect();
    if (!box || asking.current || !document.hasFocus()) return new Set();
    const inSight = [...scroller.current!.querySelectorAll<HTMLElement>('[data-id]')]
      .filter((e) => {
        const r = e.getBoundingClientRect();
        return (whole || r.bottom > box.top + 8) && r.top < box.bottom - 8;
      })
      .map((e) => e.dataset.id!);
    const read = new Set(inSight.filter((id) => seen.has(id)));
    const ids = records.filter((r) => r.unread && read.has(r.id)).map((r) => r.id);
    // Messages below the ones in sight must stay unread, so this needs the newest one to be seen.
    const older = whole && records[0] && read.has(records[0].id) ? markOlder : undefined;
    if (ids.length || older) {
      asking.current = true;
      const mark = older ?? (() => api('history/read', radio, { ids: ids.slice(0, idsPerRequest) }));
      mark()
        .then(onMarked)
        .catch((e) => onError(message(e)))
        .finally(() => {
          asking.current = false;
        });
    }
    return new Set(inSight);
  };
  useEffect(() => {
    let seen = new Set<string>();
    const timer = setInterval(() => {
      seen = look.current(seen);
    }, 1000);
    return () => clearInterval(timer);
  }, []);
}
