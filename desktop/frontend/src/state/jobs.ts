// Job centre (docs/ux/07 §4.3, S4b skeleton): long operations register here so the status bar can show what is
// running on which radio while their own panel shows the details. Finished jobs stay in memory (last 500).
import { createStore } from './store.ts';

export type JobState = 'running' | 'succeeded' | 'failed';
export type Job = {
  id: number;
  label: string;
  radio?: string;
  startedAt: number;
  state: JobState;
  message?: string;
  finishedAt?: number;
};
export type Jobs = { running: Job[]; recent: Job[] };

export const maxRecentJobs = 500;
const empty: Jobs = { running: [], recent: [] };
export const jobStore = createStore<Jobs>(empty);
let nextID = 1;

export function startJob(label: string, radio?: string, now = Date.now()): number {
  const id = nextID++;
  jobStore.set((j) => ({ ...j, running: [...j.running, { id, label, radio, startedAt: now, state: 'running' }] }));
  return id;
}

/** Moves a running job to the recent list, newest first. Finishing an unknown or finished job does nothing. */
export function finishJob(id: number, state: Exclude<JobState, 'running'>, message?: string, now = Date.now()) {
  jobStore.set((j) => {
    const job = j.running.find((x) => x.id === id);
    if (!job) return j;
    return {
      running: j.running.filter((x) => x.id !== id),
      recent: [{ ...job, state, message, finishedAt: now }, ...j.recent].slice(0, maxRecentJobs),
    };
  });
}

/** Runs `task` as a job: finished as succeeded, or as failed with the error text (the error is rethrown). */
export async function runJob<T>(label: string, radio: string | undefined, task: () => Promise<T>): Promise<T> {
  const id = startJob(label, radio);
  try {
    const v = await task();
    finishJob(id, 'succeeded');
    return v;
  } catch (e) {
    finishJob(id, 'failed', e instanceof Error ? e.message : String(e));
    throw e;
  }
}

/** How far a job is, in one word. */
export const jobOutcome = { running: 'running', succeeded: 'done', failed: 'failed' } as const satisfies Record<
  JobState,
  string
>;

export const elapsedSeconds = (from: number, to: number) => Math.max(0, Math.round((to - from) / 1000));

/** Running jobs as plain text, for the status bar and its accessible name. */
export function jobsSummary(running: Job[], now: number): string {
  if (!running.length) return 'No jobs running';
  const first = running[0],
    more = running.length - 1;
  return `${first.label}${first.radio ? ` (${first.radio})` : ''} · ${elapsedSeconds(first.startedAt, now)} s${more ? ` · +${more} more` : ''}`;
}

export function resetJobsForTests() {
  jobStore.set(() => empty);
  nextID = 1;
}
