import test from 'node:test';
import assert from 'node:assert/strict';
import type { RecordItem, State, Target } from '../../bridge/types.ts';
import type { ObservedNode } from '../../observe/contract.ts';
import {
  composerFor,
  conversationID,
  conversationName,
  draftTo,
  entries,
  peopleOf,
  preview,
  recipients,
  releaseBlocked,
  replyChannel,
  senderName,
  textLimit,
  type Names,
} from './conversations.ts';

const key = (c: string) => c.repeat(64);
const observed = (node: string, name = '', more: Partial<ObservedNode> = {}): ObservedNode => ({
  node,
  firmware: node.startsWith('!') ? 'meshtastic' : 'meshcore',
  name,
  ...more,
});
const contact = (k: string, name: string, role = 1) => ({ key: k, name, role });
const core = (contacts: ReturnType<typeof contact>[], ready = true) =>
  ({ meshcore: { ready, contacts, self: { key: key('e') } } }) as unknown as State;
const names = (people: Names['people'] = new Map(), channels: Names['channels'] = []): Names => ({ people, channels });
const record = (more: Partial<RecordItem>): RecordItem => ({
  id: 'x',
  target: {},
  text: 'hello',
  conversation: 'channel:0',
  outgoing: false,
  status: 'received',
  created: '2026-01-01T10:00:00Z',
  unread: false,
  ...more,
});
const target: Target = { protocol: 'meshtastic', identity: '12345678', kind: 'serial', address: 'COM5', network: 'aa' };

test('names come from earlier observations and the connected radio wins; the radio itself is nobody to write to', () => {
  const people = peopleOf(
    {
      local: 0x12345678,
      nodes: [
        { id: 0xabcd, name: 'New name', short: 'NN' },
        { id: 0x12345678, name: 'Me', short: 'M' },
      ],
    } as State,
    [observed('!0000abcd', 'Old name'), observed('!87654321', 'Away'), observed('!12345678', 'Me')],
  );
  const n = names(people);
  assert.equal(conversationName('node:0000abcd', n), 'New name');
  assert.equal(conversationName('node:87654321', n), 'Away');
  assert.equal(conversationID('node:87654321', n), '!87654321');
  assert.equal(conversationName('node:0badc0de', n), '!0badc0de');
  assert.equal(conversationID('node:0badc0de', n), '');
  assert.equal(people.has('12345678'), false);
});

test('a connected MeshCore radio only sends to its contacts; repeaters never read', () => {
  const heard = [observed(key('a'), 'Heard'), observed(key('b'), 'Hill', { role: 'repeater' })];
  const canReceive = (s?: State) => [...peopleOf(s, heard).values()].filter((p) => p.canReceive).map((p) => p.name);
  assert.deepEqual(canReceive(), ['Heard']);
  assert.deepEqual(canReceive(core([contact(key('c'), 'Ann'), contact(key('d'), 'Relay', 2)])), ['Ann']);
});

test('a key prefix is resolved only when it fits one person', () => {
  const people = peopleOf(
    core([contact('ab'.repeat(32), 'Ann'), contact('cd01'.repeat(16), 'Bo'), contact('cd02'.repeat(16), 'Cy')]),
    [],
  );
  const n = names(people);
  assert.equal(conversationName('peer:abababababab', n), 'Ann');
  assert.equal(conversationName('peer:cd', n) === 'Bo' || conversationName('peer:cd', n) === 'Cy', false);
  assert.equal(senderName(record({ sender: 'AB'.repeat(32) }), n), 'Ann');
  assert.equal(senderName(record({}), n), '');
  assert.equal(senderName(record({ outgoing: true }), n), 'You');
});

test('channels have a name, or a number people can find in the settings', () => {
  const n = names(undefined, [
    { index: 0, name: '' },
    { index: 2, name: 'Hiking' },
  ]);
  assert.equal(conversationName('channel:0', n), 'Primary channel');
  assert.equal(conversationName('channel:2', n), 'Hiking');
  assert.equal(conversationName('channel:5', n), 'Channel 5');
  assert.equal(conversationName('unknown', n), 'Unknown conversation');
});

test('the list keeps the order of the backend and adds the channels without messages', () => {
  const n = names(undefined, [
    { index: 0, name: '' },
    { index: 1, name: 'Club' },
  ]);
  const list = entries(
    [
      { conversation: 'node:0000abcd', unread: 2, queued: 0, last: record({}) },
      { conversation: 'channel:0', unread: 0, queued: 1, last: record({ outgoing: true, status: 'queued' }) },
    ],
    n,
  );
  assert.deepEqual(
    list.map((e) => e.name),
    ['!0000abcd', 'Primary channel', 'Club'],
  );
  assert.equal(preview(list[0].summary!), 'hello');
  assert.equal(preview(list[1].summary!), 'In outbox: hello');
  assert.equal(
    preview({ ...list[1].summary!, last: record({ outgoing: true, status: 'mesh acknowledged' }) }),
    'You: hello',
  );
});

test('recipients are channels, then people by name, then those without one', () => {
  const people = peopleOf(
    {
      nodes: [
        { id: 2, name: '', short: '' },
        { id: 3, name: 'Zed', short: 'Z' },
        { id: 4, name: 'Amy', short: 'A' },
      ],
    } as State,
    [],
  );
  const list = recipients(names(people, [{ index: 0, name: '' }]));
  assert.deepEqual(
    list.map((r) => r.label),
    ['Primary channel', 'Amy', 'Zed', '!00000002'],
  );
  assert.equal(list[1].value, 'node:00000004');
});

test('a direct message goes over the channel the other side used, unless that is gone', () => {
  const n = names(undefined, [
    { index: 0, name: '' },
    { index: 3, name: 'Club' },
  ]);
  const sent = record({ outgoing: true, channel: 0 });
  assert.equal(replyChannel([sent, record({ channel: 3 })], n), 3);
  assert.equal(replyChannel([record({ channel: 6 }), sent], n), 0);
  assert.equal(replyChannel([], n), 0);
});

test('drafts are addressed the way each firmware expects', () => {
  assert.deepEqual(draftTo('meshtastic', 'channel:2', 'hi'), { to: 0xffffffff, peer: '', channel: 2, text: 'hi' });
  assert.deepEqual(draftTo('meshtastic', 'node:0000abcd', 'hi', 3), { to: 0xabcd, peer: '', channel: 3, text: 'hi' });
  assert.deepEqual(draftTo('meshcore', 'channel:2', 'hi'), { to: 0, peer: '', channel: 2, text: 'hi' });
  assert.deepEqual(draftTo('meshcore', `peer:${key('a')}`, 'hi'), { to: 0, peer: key('a'), channel: null, text: 'hi' });
  assert.equal(draftTo('meshcore', 'node:0000abcd', 'hi'), undefined);
  assert.equal(draftTo('meshtastic', 'unknown', 'hi'), undefined);
});

test('the limit counts the name a MeshCore radio puts in front of a channel message', () => {
  assert.equal(textLimit('meshtastic', 'channel:0', 'x'.repeat(31)), 200);
  assert.equal(textLimit('meshcore', `peer:${key('a')}`, 'x'.repeat(31)), 133);
  assert.equal(textLimit('meshcore', 'channel:0', 'Ann'), 133);
  assert.equal(textLimit('meshcore', 'channel:0', 'ü'.repeat(15)), 128);
});

test('a text is sent, kept in the outbox, or refused with a reason', () => {
  const at = (more: Partial<Parameters<typeof composerFor>[0]>) =>
    composerFor({ conversation: 'channel:0', target, ready: true, names: names(), ...more });
  assert.deepEqual(at({}), { mode: 'send' });
  assert.deepEqual(at({ ready: false }), { mode: 'outbox' });
  assert.match(at({ target: {}, ready: false }).blocked!, /Connect a radio/);
  assert.match(at({ target: { ...target, network: '' } }).blocked!, /channels/);
  const meshcore: Target = { ...target, protocol: 'meshcore' },
    ann = `peer:${key('a')}`;
  assert.match(at({ conversation: ann }).blocked!, /firmware/);
  assert.match(at({ conversation: ann, target: meshcore }).blocked!, /contact/);
  // Without a connection the contacts are not known, so the draft may wait.
  assert.equal(at({ conversation: ann, target: meshcore, ready: false }).blocked, undefined);
  assert.match(at({ conversation: 'peer:abab', target: meshcore, ready: false }).blocked!, /contact/);
  const known = names(peopleOf(core([contact(key('a'), 'Ann'), contact(key('b'), 'Hill', 2)]), []));
  assert.equal(at({ conversation: ann, target: meshcore, names: known }).blocked, undefined);
  assert.match(at({ conversation: `peer:${key('b')}`, target: meshcore, names: known }).blocked!, /passes messages on/);
});

test('a queued message is only released to the radio and channels it was written for', () => {
  const queued = record({ outgoing: true, status: 'queued', target });
  assert.equal(releaseBlocked(queued, target, true), undefined);
  assert.match(releaseBlocked(queued, target, false)!, /Connect/);
  assert.match(releaseBlocked(queued, { ...target, network: 'bb' }, true)!, /changed/);
});
