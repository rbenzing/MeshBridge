// One scheduler for all polling (docs/ux/07 §4.2). Each task runs at once, then again `ms` after it finished, so a
// slow request never overlaps itself. While the window is hidden, intervals stretch to `hiddenMs` unless a task
// keeps its pace (the unread count behind the window title); showing the window again runs waiting tasks at once.

export type PollOptions = { keepWhenHidden?: boolean };
type Clock = { setTimeout: (f: () => void, ms: number) => unknown; clearTimeout: (t: unknown) => void };
type Visibility = { hidden: () => boolean; onChange: (listener: () => void) => () => void };
type Entry = {
  task: () => Promise<void>;
  ms: number;
  keep: boolean;
  timer?: unknown;
  running: boolean;
  removed: boolean;
};

export function createPoller(clock: Clock, visibility: Visibility, hiddenMs = 5000) {
  const entries = new Set<Entry>();
  const interval = (e: Entry) => (visibility.hidden() && !e.keep ? Math.max(e.ms, hiddenMs) : e.ms);
  const schedule = (e: Entry) => {
    if (!e.removed) e.timer = clock.setTimeout(() => void tick(e), interval(e));
  };
  async function tick(e: Entry) {
    e.timer = undefined;
    e.running = true;
    try {
      await e.task();
    } catch {
      /* each task reports its own errors */
    } finally {
      e.running = false;
      schedule(e);
    }
  }
  let off: (() => void) | undefined;
  const onVisibility = () => {
    if (visibility.hidden()) return;
    for (const e of entries)
      if (!e.running && e.timer !== undefined) {
        clock.clearTimeout(e.timer);
        void tick(e);
      }
  };
  return {
    add(task: () => Promise<void>, ms: number, { keepWhenHidden = false }: PollOptions = {}): () => void {
      const e: Entry = { task, ms, keep: keepWhenHidden, running: false, removed: false };
      entries.add(e);
      off ??= visibility.onChange(onVisibility);
      void tick(e);
      return () => {
        e.removed = true;
        if (e.timer !== undefined) clock.clearTimeout(e.timer);
        entries.delete(e);
        if (!entries.size) {
          off?.();
          off = undefined;
        }
      };
    },
    size: () => entries.size,
  };
}

const browserVisibility: Visibility = {
  hidden: () => typeof document !== 'undefined' && document.visibilityState === 'hidden',
  onChange: (l) => {
    if (typeof document === 'undefined') return () => {};
    document.addEventListener('visibilitychange', l);
    return () => document.removeEventListener('visibilitychange', l);
  },
};
export const poller = createPoller(
  { setTimeout: (f, ms) => setTimeout(f, ms), clearTimeout: (t) => clearTimeout(t as ReturnType<typeof setTimeout>) },
  browserVisibility,
);
