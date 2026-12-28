// The messages of one view, newest first as the history route returns them. The newest page is polled; older pages are
// added when asked for and stay loaded.
import type { History, RecordItem } from '../../bridge/types.ts';

export type Thread = {
  records: RecordItem[];
  /** Where the next older page starts (the route's `before`); 0 when everything is loaded. */
  next: number;
};
export type Page = Pick<History, 'records' | 'next'>;
const time = (r: RecordItem) => Date.parse(r.created);

/**
 * The newest page replaces its part of the thread; what was loaded beyond it stays. When the two do not touch, there may
 * be messages between them that nobody has read from the backend, so the thread starts over with the page.
 */
export function withNewest(thread: Thread | undefined, page: Page): Thread {
  const oldest = page.records.at(-1);
  if (!thread || !oldest || !page.next) return { records: page.records, next: page.next };
  const ids = new Set(page.records.map((r) => r.id));
  if (!thread.records.some((r) => ids.has(r.id))) return { records: page.records, next: page.next };
  const older = thread.records.filter((r) => !ids.has(r.id) && time(r) <= time(oldest));
  return {
    records: [...page.records, ...older],
    // New messages push the start of the newest page up; the loaded part still ends where it did.
    next: older.length ? thread.next : page.next,
  };
}
export function withOlder(thread: Thread, page: Page): Thread {
  const ids = new Set(thread.records.map((r) => r.id));
  return { records: [...thread.records, ...page.records.filter((r) => !ids.has(r.id))], next: page.next };
}
export const without = (thread: Thread, id: string): Thread => ({
  ...thread,
  records: thread.records.filter((r) => r.id !== id),
});

/** The history route for one page of a view. An empty conversation means all of them. */
export function historyRoute(
  view: { conversation: string; query: string; earlier: boolean },
  { before = 0, limit = 100 } = {},
) {
  const p = new URLSearchParams({
    q: view.query,
    conversation: view.conversation,
    current: view.earlier ? '0' : '1',
    limit: String(limit),
  });
  if (before) p.set('before', String(before));
  return `history?${p}`;
}

type Request = <T>(route: string, body?: unknown) => Promise<T>;
/** The server accepts bodies up to 16 KiB. */
export const idsPerRequest = 100;
/** Marks every unread message of a view as read, not only the loaded ones. */
export async function markAllRead(request: Request, view: Parameters<typeof historyRoute>[0]) {
  let before = 0;
  do {
    const page: Page = await request<History>(historyRoute(view, { before, limit: 500 }));
    const ids = page.records.filter((r) => r.unread).map((r) => r.id);
    for (let i = 0; i < ids.length; i += idsPerRequest)
      await request('history/read', { ids: ids.slice(i, i + idsPerRequest) });
    before = page.next;
  } while (before);
}
