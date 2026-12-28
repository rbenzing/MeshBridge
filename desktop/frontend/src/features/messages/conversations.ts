// Who a conversation is with, in words, and what may be sent to it. A conversation is named by the backend
// (internal/chat/store.go Conversation): "channel:2", "node:87654321" (Meshtastic) or "peer:<public key>" (MeshCore).
import type { ConversationSummary, Protocol, RecordItem, State, Target } from '../../bridge/types.ts';
import { utf8Bytes } from '../../config/validate.ts';
import { sameTarget } from '../../bridge/identity.ts';
import type { ObservedNode } from '../../observe/contract.ts';

export type Person = { id: string; name: string; canReceive: boolean };
export type Channel = { index: number; name: string };
export type Names = {
  people: Map<string, Person>;
  /** The channels in use on the radio, as far as it was read. */
  channels: Channel[];
};
const repeater = 2;
/** The node number that stands for everyone. */
export const broadcast = 0xffffffff;
const hex = (n: number) => (n >>> 0).toString(16).padStart(8, '0');

/**
 * Everyone who can be written to, by node number or public key. Names come from what was heard before (also without a
 * connection) and from the connected radio, which wins. A MeshCore radio only sends to its own contacts, so while it is
 * connected nobody else can receive; repeaters never can.
 */
export function peopleOf(state: State | undefined, observed: ObservedNode[]): Names['people'] {
  const people = new Map<string, Person>();
  const core = state?.meshcore;
  for (const n of observed) {
    const id = n.node.replace(/^!/, '').toLowerCase();
    people.set(id, {
      id,
      name: n.name || n.shortName || '',
      canReceive: n.role !== 'repeater' && !(core?.ready && n.firmware === 'meshcore'),
    });
  }
  for (const n of state?.nodes ?? [])
    people.set(hex(n.id), {
      id: hex(n.id),
      name: n.name || n.short || people.get(hex(n.id))?.name || '',
      canReceive: true,
    });
  for (const c of core?.contacts ?? [])
    people.set(c.key.toLowerCase(), { id: c.key.toLowerCase(), name: c.name, canReceive: c.role !== repeater });
  people.delete(state?.local ? hex(state.local) : '');
  people.delete(core?.self.key.toLowerCase() ?? '');
  return people;
}

/** What identifies a person when the name does not: "!87654321", or the start of a public key. */
export const shortID = (id: string) => (id.length <= 8 ? `!${id}` : id.slice(0, 12));
/** A MeshCore message can name its sender by the first bytes of the key only. */
function person(id: string, { people }: Names) {
  const exact = people.get(id);
  if (exact || id.length <= 8) return exact;
  const starting = [...people.values()].filter((p) => p.id.startsWith(id));
  return starting.length === 1 ? starting[0] : undefined;
}
export const personName = (id: string, names: Names) => person(id, names)?.name || shortID(id);
export const channelName = (index: number, names: Names) =>
  names.channels.find((c) => c.index === index)?.name || (index === 0 ? 'Primary channel' : `Channel ${index}`);

export function conversationName(id: string, names: Names): string {
  const [kind, rest] = split(id);
  if (kind === 'channel') return channelName(Number(rest), names);
  return kind === 'node' || kind === 'peer' ? personName(rest, names) : 'Unknown conversation';
}
function split(id: string): [kind: string, rest: string] {
  const at = id.indexOf(':');
  return at < 0 ? ['', ''] : [id.slice(0, at), id.slice(at + 1)];
}
/** The identifier shown beside a name; nothing for a channel or where the name already is the identifier. */
export function conversationID(id: string, names: Names) {
  const [kind, rest] = split(id);
  return (kind === 'node' || kind === 'peer') && person(rest, names)?.name ? shortID(rest) : '';
}
export const channelConversation = (index: number) => `channel:${index}`;
export const personConversation = (id: string) => (id.length <= 8 ? `node:${id}` : `peer:${id}`);

/** The sender of a message. A MeshCore channel message names its sender only in its text. */
export const senderName = (r: RecordItem, names: Names) =>
  r.outgoing ? 'You' : r.sender ? personName(r.sender.toLowerCase(), names) : '';

/** The last message of a conversation in one line. */
export function preview({ last }: ConversationSummary) {
  if (last.status === 'queued') return `In outbox: ${last.text}`;
  return last.outgoing ? `You: ${last.text}` : last.text;
}

export type Entry = { id: string; name: string; summary?: ConversationSummary };
/** The conversation list: the newest first, then the channels nobody has written on yet. */
export function entries(summaries: ConversationSummary[], names: Names): Entry[] {
  const listed = new Set(summaries.map((s) => s.conversation));
  return [
    ...summaries.map((s) => ({ id: s.conversation, name: conversationName(s.conversation, names), summary: s })),
    ...names.channels
      .map((c) => channelConversation(c.index))
      .filter((id) => !listed.has(id))
      .map((id) => ({ id, name: conversationName(id, names) })),
  ];
}

/** Who a new message can go to: channels first, then people by name; those without a name last. */
export function recipients(names: Names) {
  const people = [...names.people.values()].filter((p) => p.canReceive);
  const order = (p: Person) => (p.name ? 0 : 1);
  people.sort((a, b) => order(a) - order(b) || a.name.localeCompare(b.name) || a.id.localeCompare(b.id));
  return [
    ...names.channels.map((c) => ({
      value: channelConversation(c.index),
      label: channelName(c.index, names),
      description: 'Everyone on this channel',
    })),
    ...people.map((p) => ({
      value: personConversation(p.id),
      label: p.name || shortID(p.id),
      description: p.name ? shortID(p.id) : undefined,
    })),
  ];
}

/**
 * The channel a direct Meshtastic message goes over: the one the other side used last, otherwise the one of the last
 * message to it. `records` are newest first.
 */
export function replyChannel(records: RecordItem[], names: Names): number {
  const usable = (r: RecordItem) =>
    r.channel != null && (r.channel === 0 || names.channels.some((c) => c.index === r.channel));
  const last = records.find((r) => !r.outgoing && usable(r)) ?? records.find(usable);
  return last?.channel ?? 0;
}

/** Bytes that fit in one message. On a MeshCore channel the radio puts its own name in front of the text. */
export function textLimit(protocol: Protocol | undefined, conversation: string, ownName = '') {
  if (protocol !== 'meshcore') return 200;
  return split(conversation)[0] === 'channel' ? Math.min(133, 160 - utf8Bytes(ownName) - 2) : 133;
}

/** The body of the outbox route for a text to a conversation; undefined when that has no address on this firmware. */
export function draftTo(protocol: Protocol | undefined, conversation: string, text: string, overChannel = 0) {
  const [kind, rest] = split(conversation),
    mesh = protocol === 'meshtastic';
  if (kind === 'channel') return { to: mesh ? broadcast : 0, peer: '', channel: Number(rest), text };
  if (kind === 'node' && mesh) return { to: parseInt(rest, 16), peer: '', channel: overChannel, text };
  if (kind === 'peer' && !mesh) return { to: 0, peer: rest, channel: null, text };
  return undefined;
}

export type Composer = { mode: 'send' | 'outbox'; blocked?: string };
/** Whether a text can be sent now, can wait in the outbox, or neither, and then why. */
export function composerFor({
  conversation,
  target,
  ready,
  names,
}: {
  conversation: string;
  target?: Target;
  ready: boolean;
  names: Names;
}): Composer {
  const mode = ready ? 'send' : 'outbox';
  const [kind, rest] = split(conversation);
  if (!target?.identity) return { mode, blocked: 'Connect a radio first, so that MeshBridge knows who is writing.' };
  if (!target.network)
    return { mode, blocked: 'MeshBridge has not read the channels of this radio yet. Connect it and wait a moment.' };
  if (!draftTo(target.protocol, conversation, ''))
    return { mode, blocked: 'This conversation cannot be answered with the firmware of this radio.' };
  if (kind === 'peer') {
    const contact = names.people.get(rest);
    if (rest.length !== 64 || (ready && !contact))
      return {
        mode,
        blocked: 'The radio does not have this person as a contact. Add them under Nodes & map › Contacts to answer.',
      };
    if (contact && !contact.canReceive)
      return { mode, blocked: 'This node passes messages on but does not read them.' };
  }
  return { mode };
}

/** Why a message in the outbox cannot be released now. */
export function releaseBlocked(r: RecordItem, target: Target | undefined, ready: boolean): string | undefined {
  if (!ready || !target) return 'Connect the radio to release this message.';
  if (!sameTarget(target, r.target))
    return 'The radio or its channels changed since this was written. Use the text again in a new message.';
  return undefined;
}

/** "14:05" today, with the date before that. */
export function timeText(created: string, now = new Date()) {
  const at = new Date(created),
    today = at.toDateString() === now.toDateString();
  return at.toLocaleString([], today ? { timeStyle: 'short' } : { dateStyle: 'medium', timeStyle: 'short' });
}
