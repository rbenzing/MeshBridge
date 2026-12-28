// What the Activity page lists: every job of this session, narrowed to a radio or to how it ended.
import { elapsedSeconds, type Job, type Jobs, type JobState } from '../../state/jobs.ts';
import { duration } from '../format.ts';

export type ResultFilter = 'all' | JobState;
export const resultFilters: { value: ResultFilter; label: string }[] = [
  { value: 'all', label: 'Every result' },
  { value: 'running', label: 'Running' },
  { value: 'succeeded', label: 'Done' },
  { value: 'unverified', label: 'Not confirmed' },
  { value: 'failed', label: 'Failed' },
];

/** Running jobs first, then the finished ones, the latest at the top. An empty `radio` means every radio. */
export const listJobs = ({ running, recent }: Jobs, radio: string, result: ResultFilter): Job[] =>
  [...running, ...recent].filter((j) => (!radio || j.radio === radio) && (result === 'all' || j.state === result));

/** The radios that have done something, for the filter. Removed ones stay as long as their entries do. */
export const radiosOf = ({ running, recent }: Jobs): string[] =>
  [...new Set([...running, ...recent].flatMap((j) => j.radio ?? []))].sort();

/** The time, with the day once that is no longer today: MeshBridge can run for days. */
export function startedAt(at: number, now: number): string {
  const when = new Date(at),
    time = when.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  return when.toDateString() === new Date(now).toDateString()
    ? time
    : `${when.toLocaleDateString([], { month: 'short', day: 'numeric' })}, ${time}`;
}

export function took(job: Job, now: number): string {
  const seconds = elapsedSeconds(job.startedAt, job.finishedAt ?? now);
  return seconds ? duration(seconds) : 'under 1 s';
}
