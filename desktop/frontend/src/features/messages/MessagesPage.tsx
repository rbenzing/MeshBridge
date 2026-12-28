import React, { useCallback, useEffect, useRef, useState } from 'react';
import { api, message } from '../../bridge/api';
import type { ConversationList, State } from '../../bridge/types';
import { useLongOp, type LongOp } from '../../state/useLongOp';
import { usePoll } from '../../state/usePoll';
import { Banner } from '../../ui/Banner';
import { Button } from '../../ui/Button';
import { EmptyState } from '../../ui/EmptyState';
import { Listbox } from '../../ui/Listbox';
import { SearchField } from '../../ui/SearchField';
import { TechnicalDetails } from '../TechnicalDetails';
import { conversationName, entries, preview, timeText } from './conversations';
import { NewMessage } from './NewMessage';
import { ThreadPane } from './ThreadPane';
import { useNames } from './useNames';
import './messages.css';

/** What the right side shows: one conversation, every conversation (''), or the choice of whom to write to. */
type Selection = { kind: 'conversation'; id: string; write?: boolean } | { kind: 'new' };
export type MessagesProps = { radio: string; state?: State; onRadios: () => void };

/**
 * Messages (docs/ux/03 §4.4): the conversations of a radio beside the selected one. This part stays while another page is
 * open, because it holds the unsent texts and the outcome of a message that is still being sent; everything that reads
 * from the backend is in MessagesView and stops with it.
 */
export function MessagesPage({
  shown,
  writeTo,
  ...props
}: MessagesProps & {
  shown: boolean;
  /** A conversation another page asks to open, or a new message without one; every request is a new object. */
  writeTo?: { conversation?: string };
}) {
  const [selection, setSelection] = useState<Selection>(),
    [texts, setTexts] = useState<Record<string, string>>({}),
    [earlier, setEarlier] = useState(false);
  const op = useLongOp({ radio: props.radio });
  useEffect(() => {
    if (!writeTo) return;
    const { conversation: id } = writeTo;
    setSelection(id === undefined ? { kind: 'new' } : { kind: 'conversation', id, write: true });
  }, [writeTo]);
  const setText = useCallback(
    (conversation: string, change: (text: string) => string) =>
      setTexts((all) => ({ ...all, [conversation]: change(all[conversation] ?? '') })),
    [],
  );
  if (!shown) return null;
  return <MessagesView {...props} {...{ selection, setSelection, texts, setText, earlier, setEarlier, op }} />;
}

function MessagesView({
  radio,
  state,
  onRadios,
  selection,
  setSelection,
  texts,
  setText,
  earlier,
  setEarlier,
  op,
}: MessagesProps & {
  selection?: Selection;
  setSelection: (s: Selection) => void;
  texts: Record<string, string>;
  setText: (conversation: string, change: (text: string) => string) => void;
  earlier: boolean;
  setEarlier: (on: boolean) => void;
  op: LongOp;
}) {
  const [list, setList] = useState<ConversationList>(),
    [error, setError] = useState(''),
    [query, setQuery] = useState(''),
    [searchKey, setSearchKey] = useState(0);
  const latest = useRef(0),
    search = useRef<HTMLInputElement>(null);
  const refresh = useCallback(async () => {
    const id = ++latest.current;
    try {
      const l = await api<ConversationList>(`history/conversations?current=${earlier ? 0 : 1}`, radio);
      if (id !== latest.current) return;
      setList(l);
      setError('');
    } catch (e) {
      if (id === latest.current) setError(message(e));
    }
  }, [radio, earlier]);
  usePoll(refresh, 1500);
  const { names, problem } = useNames(radio, state, list?.target.identity);
  const all = list && entries(list.conversations, names);

  // The page opens on the conversation with the newest message and stays there when another one gets a message.
  const first = all?.[0]?.id;
  useEffect(() => {
    if (!selection && first !== undefined) setSelection({ kind: 'conversation', id: first });
  }, [selection, first, setSelection]);
  const open = (id: string, write = false) => {
    // What went wrong belongs to the view it was started in.
    if (selection?.kind !== 'conversation' || selection.id !== id) op.setError('');
    setSelection({ kind: 'conversation', id, write });
    if (query) {
      setQuery('');
      setSearchKey((n) => n + 1);
    }
  };
  const compose = useCallback(() => setSelection({ kind: 'new' }), [setSelection]);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!e.ctrlKey || e.altKey || e.shiftKey || e.metaKey || document.querySelector('dialog[open]')) return;
      const key = e.key.toLowerCase();
      if (key === 'f') search.current?.focus();
      else if (key === 'n') compose();
      else return;
      e.preventDefault();
    };
    addEventListener('keydown', onKey);
    return () => removeEventListener('keydown', onKey);
  }, [compose]);

  if (error && !list)
    return (
      <Banner variant="error" raised title="The messages could not be read">
        <TechnicalDetails>{error}</TechnicalDetails>
      </Banner>
    );
  if (!list || !all) return <p role="status">Reading the messages…</p>;
  if (!all.length && !list.hidden.messages && !list.target.identity)
    return (
      <EmptyState
        icon="message-square"
        title="No messages yet"
        action={
          <Button variant="primary" onClick={onRadios}>
            Go to Radios
          </Button>
        }
      >
        Connect a radio with Meshtastic or MeshCore firmware to send and read messages.
      </EmptyState>
    );

  const unread = list.conversations.reduce((n, c) => n + c.unread, 0);
  const selected = selection?.kind === 'conversation' ? selection.id : undefined;
  // A person nobody has written with yet is in the list from the moment they are chosen.
  const shown =
    selected && !all.some((e) => e.id === selected)
      ? [{ id: selected, name: conversationName(selected, names) }, ...all]
      : all;
  return (
    <>
      {error && (
        <Banner variant="error" raised title="New messages cannot be read right now">
          <TechnicalDetails>{error}</TechnicalDetails>
        </Banner>
      )}
      {state?.meshcore?.error && (
        <Banner variant="warning" title="The radio reported a problem">
          <TechnicalDetails>{state.meshcore.error}</TechnicalDetails>
        </Banner>
      )}
      <div className="messages">
        <div className="messages__side">
          <Button variant="primary" icon="plus" aria-keyshortcuts="Control+N" onClick={compose}>
            New message
          </Button>
          <SearchField
            key={searchKey}
            ref={search}
            label="Search messages"
            placeholder="Search messages"
            shortcut="Ctrl+F"
            onSearch={setQuery}
          />
          <div className="messages__list">
            <Listbox
              label="Conversations"
              value={query ? '' : (selected ?? '-')}
              onChange={(id) => open(id)}
              options={[
                { value: '', label: 'All messages', unread },
                ...shown.map(({ id, name, summary }) => ({
                  value: id,
                  label: name,
                  secondary: summary ? preview(summary) : 'No messages yet',
                  unread: summary?.unread,
                })),
              ]}
              renderExtra={({ value }) => {
                const summary = shown.find((e) => e.id === value)?.summary;
                return summary && <span className="messages__when">{timeText(summary.last.created)}</span>;
              }}
            />
          </div>
          {(list.hidden.messages > 0 || earlier) && (
            <div className="messages__earlier">
              {earlier ? (
                'Messages from earlier connections are shown too.'
              ) : (
                <>
                  {list.hidden.messages === 1 ? '1 message' : `${list.hidden.messages} messages`} from an earlier
                  connection or other channel settings {list.hidden.messages === 1 ? 'is' : 'are'} hidden
                  {list.hidden.unread > 0 && ` (${list.hidden.unread} unread)`}.
                </>
              )}
              <Button variant="ghost" size="sm" onClick={() => setEarlier(!earlier)}>
                {earlier ? 'Hide them' : 'Show them'}
              </Button>
            </div>
          )}
          {problem && (
            <div className="messages__earlier">
              Some names could not be read, so numbers are shown instead.
              <TechnicalDetails>{problem}</TechnicalDetails>
            </div>
          )}
        </div>
        {!query && selection?.kind === 'new' ? (
          <NewMessage names={names} protocol={list.target.protocol} onChoose={(id) => open(id, true)} />
        ) : (
          <ThreadPane
            // A new view starts at its newest message with nothing loaded.
            key={`${query}\n${selected ?? ''}\n${earlier}`}
            radio={radio}
            view={{ conversation: query ? '' : (selected ?? ''), query, earlier }}
            list={list}
            names={names}
            ownName={state?.meshcore?.self.name}
            text={texts[selected ?? ''] ?? ''}
            onText={(change) => setText(selected ?? '', change)}
            focusText={selection?.kind === 'conversation' && !!selection.write}
            onOpen={open}
            onChanged={refresh}
            op={op}
          />
        )}
      </div>
    </>
  );
}
