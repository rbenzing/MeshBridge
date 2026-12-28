import test from 'node:test';
import assert from 'node:assert/strict';
import type { Job, Jobs } from '../../state/jobs.ts';
import { listJobs, radiosOf, startedAt, took } from './activity.ts';

const noon = new Date(2026, 5, 10, 12, 0, 0).getTime();
const job = (id: number, over: Partial<Job> = {}): Job => ({
  id,
  label: `job ${id}`,
  startedAt: noon,
  finishedAt: noon + 2000,
  state: 'succeeded',
  ...over,
});
const jobs: Jobs = {
  running: [job(4, { state: 'running', radio: 'hill', finishedAt: undefined })],
  recent: [job(3, { radio: 'base', state: 'failed' }), job(2, { radio: 'hill', state: 'unverified' }), job(1)],
};
const ids = (list: Job[]) => list.map((j) => j.id);

test('running jobs come first, then the latest; both filters narrow the list', () => {
  assert.deepEqual(ids(listJobs(jobs, '', 'all')), [4, 3, 2, 1]);
  assert.deepEqual(ids(listJobs(jobs, 'hill', 'all')), [4, 2]);
  assert.deepEqual(ids(listJobs(jobs, '', 'failed')), [3]);
  assert.deepEqual(ids(listJobs(jobs, 'hill', 'unverified')), [2]);
  assert.deepEqual(ids(listJobs(jobs, 'base', 'running')), []);
});

test('the filter offers each radio once; what is about no radio adds none', () => {
  assert.deepEqual(radiosOf(jobs), ['base', 'hill']);
  assert.deepEqual(radiosOf({ running: [], recent: [job(1)] }), []);
});

test('the day is named once it is not today', () => {
  const sameDay = startedAt(noon, noon + 3600_000),
    nextDay = startedAt(noon, noon + 24 * 3600_000);
  assert.ok(!sameDay.includes('10'), sameDay);
  assert.ok(nextDay.includes('10') && nextDay.endsWith(sameDay), nextDay);
});

test('a duration is never "0 s", and a running job counts up to now', () => {
  assert.equal(took(job(1, { finishedAt: noon + 300 }), noon), 'under 1 s');
  assert.equal(took(job(1, { finishedAt: noon + 65_000 }), noon), '1 min 5 s');
  assert.equal(took(jobs.running[0], noon + 9000), '9 s');
});
