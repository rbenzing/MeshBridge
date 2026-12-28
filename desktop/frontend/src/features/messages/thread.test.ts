import test from 'node:test';
import assert from 'node:assert/strict';
import type { RecordItem } from '../../bridge/types.ts';
import { historyRoute, markAllRead, without, withNewest, withOlder } from './thread.ts';

const record = (n: number, more: Partial<RecordItem> = {}): RecordItem => ({
  id: `m${n}`,
  target: {},
  text: `text ${n}`,
  conversation: 'channel:0',
  outgoing: false,
  status: 'received',
  created: new Date(Date.UTC(2026, 0, 1) + n * 1000).toISOString(),
  unread: false,
  ...more,
});
const newestFirst = (from: number, to: number) => Array.from({ length: from - to + 1 }, (_, i) => record(from - i));
const ids = (t: { records: RecordItem[] }) => t.records.map((r) => r.id).join(' ');

test('older pages stay loaded while new messages arrive, without a gap or a double', () => {
  let t = withNewest(undefined, { records: newestFirst(9, 7), next: 7 });
  t = withOlder(t, { records: newestFirst(6, 4), next: 4 });
  assert.equal(ids(t), 'm9 m8 m7 m6 m5 m4');
  // Two new messages push m7 and m8 out of the newest page.
  t = withNewest(t, { records: newestFirst(11, 9), next: 9 });
  assert.equal(ids(t), 'm11 m10 m9 m8 m7 m6 m5 m4');
  assert.equal(t.next, 4);
});

test('a page that does not reach the loaded messages replaces them, so that none is missing unnoticed', () => {
  const t = withNewest(undefined, { records: newestFirst(9, 7), next: 7 });
  const later = withNewest(t, { records: newestFirst(30, 28), next: 28 });
  assert.equal(ids(later), 'm30 m29 m28');
  assert.equal(later.next, 28);
});

test('the newest page decides: a changed state is taken over and a deleted message disappears', () => {
  const t = withNewest(undefined, { records: newestFirst(9, 7), next: 7 });
  const sent = withNewest(t, { records: [record(9, { status: 'mesh acknowledged' }), record(7), record(6)], next: 6 });
  assert.equal(ids(sent), 'm9 m7 m6');
  assert.equal(sent.records[0].status, 'mesh acknowledged');
  assert.equal(sent.next, 6);
});

test('a page that holds everything replaces the thread; an empty one empties it', () => {
  const t = withNewest(undefined, { records: newestFirst(9, 7), next: 7 });
  assert.equal(ids(withNewest(t, { records: newestFirst(9, 9), next: 0 })), 'm9');
  assert.deepEqual(withNewest(t, { records: [], next: 0 }), { records: [], next: 0 });
});

test('a deleted older message leaves the thread', () => {
  assert.equal(ids(without({ records: newestFirst(3, 1), next: 0 }, 'm2')), 'm3 m1');
});

test('historyRoute asks for one conversation of the current radio unless told otherwise', () => {
  const route = (...a: Parameters<typeof historyRoute>) =>
    Object.fromEntries(new URLSearchParams(historyRoute(...a).slice(8)));
  assert.deepEqual(route({ conversation: 'node:0000abcd', query: 'a&b', earlier: false }), {
    q: 'a&b',
    conversation: 'node:0000abcd',
    current: '1',
    limit: '100',
  });
  assert.deepEqual(route({ conversation: '', query: '', earlier: true }, { before: 12, limit: 500 }), {
    q: '',
    conversation: '',
    current: '0',
    limit: '500',
    before: '12',
  });
});

test('markAllRead goes through every page and keeps each request small', async () => {
  const unread = Array.from({ length: 250 }, (_, i) => record(i, { unread: true }));
  const pages = [
    { records: unread, next: 40 },
    { records: [record(900), record(901, { unread: true })], next: 0 },
  ];
  const marked: string[][] = [],
    asked: string[] = [];
  await markAllRead(
    (async (route: string, body?: { ids: string[] }) => {
      if (route === 'history/read') return void marked.push(body!.ids);
      asked.push(route);
      return pages[asked.length - 1];
    }) as Parameters<typeof markAllRead>[0],
    { conversation: '', query: '', earlier: true },
  );
  assert.deepEqual(
    marked.map((m) => m.length),
    [100, 100, 50, 1],
  );
  assert.equal(asked.length, 2);
  assert.match(asked[1], /before=40/);
});
