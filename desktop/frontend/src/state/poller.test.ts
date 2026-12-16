import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createPoller } from './poller.ts';

// A manual clock and visibility so the scheduling is checked without real time.
function harness() {
  let now = 0,
    seq = 0;
  const timers = new Map<number, { at: number; f: () => void }>();
  let hidden = false;
  const listeners = new Set<() => void>();
  const clock = {
    setTimeout: (f: () => void, ms: number) => {
      const id = ++seq;
      timers.set(id, { at: now + ms, f });
      return id;
    },
    clearTimeout: (t: unknown) => {
      timers.delete(t as number);
    },
  };
  const visibility = {
    hidden: () => hidden,
    onChange: (l: () => void) => {
      listeners.add(l);
      return () => {
        listeners.delete(l);
      };
    },
  };
  const flush = () => new Promise<void>((r) => setImmediate(r));
  async function advance(ms: number) {
    const end = now + ms;
    for (;;) {
      const next = [...timers.entries()].filter(([, t]) => t.at <= end).sort((a, b) => a[1].at - b[1].at)[0];
      if (!next) break;
      now = next[1].at;
      timers.delete(next[0]);
      next[1].f();
      await flush();
    }
    now = end;
  }
  return {
    clock,
    visibility,
    advance,
    flush,
    setHidden: async (h: boolean) => {
      hidden = h;
      for (const l of listeners) l();
      await flush();
    },
    listeners,
    timers,
  };
}

test('a task runs at once and then every interval after it finishes', async () => {
  const h = harness(),
    p = createPoller(h.clock, h.visibility);
  const runs: number[] = [];
  let t = 0;
  const remove = p.add(async () => {
    runs.push(t);
  }, 600);
  await h.flush();
  assert.equal(runs.length, 1);
  await h.advance(1800);
  assert.equal(runs.length, 4);
  remove();
  await h.advance(5000);
  assert.equal(runs.length, 4);
  assert.equal(p.size(), 0);
  assert.equal(h.listeners.size, 0, 'the visibility listener is removed with the last task');
});

test('a slow task never overlaps itself', async () => {
  const h = harness(),
    p = createPoller(h.clock, h.visibility);
  let active = 0,
    max = 0,
    release: () => void = () => {};
  p.add(() => {
    active++;
    max = Math.max(max, active);
    return new Promise<void>((r) => {
      release = () => {
        active--;
        r();
      };
    });
  }, 100);
  await h.flush();
  await h.advance(1000);
  assert.equal(max, 1);
  assert.equal(h.timers.size, 0, 'nothing is scheduled while the task runs');
  release();
  await h.flush();
  assert.equal(h.timers.size, 1);
});

test('a failing task keeps polling', async () => {
  const h = harness(),
    p = createPoller(h.clock, h.visibility);
  let runs = 0;
  p.add(async () => {
    runs++;
    throw Error('backend down');
  }, 500);
  await h.flush();
  await h.advance(1000);
  assert.equal(runs, 3);
});

test('hidden windows stretch intervals except for tasks that keep their pace', async () => {
  const h = harness(),
    p = createPoller(h.clock, h.visibility, 5000);
  let state = 0,
    unread = 0;
  p.add(async () => {
    state++;
  }, 600);
  p.add(
    async () => {
      unread++;
    },
    1200,
    { keepWhenHidden: true },
  );
  await h.flush();
  await h.setHidden(true);
  // The timers already waiting keep their due time; the next ones use the hidden pace.
  await h.advance(10200);
  assert.ok(state <= 4, `state polled ${state} times while hidden`);
  assert.ok(unread >= 9, `unread polled ${unread} times while hidden`);
  const before = state;
  await h.setHidden(false);
  assert.equal(state, before + 1, 'showing the window runs a waiting task at once');
  await h.advance(600);
  assert.equal(state, before + 2);
});
