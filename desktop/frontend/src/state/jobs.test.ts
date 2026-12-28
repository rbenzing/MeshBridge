import { test, beforeEach } from 'node:test';
import assert from 'node:assert/strict';
import { jobStore, startJob, finishJob, runJob, resetJobsForTests, maxRecentJobs, jobsSummary } from './jobs.ts';
import { createStore } from './store.ts';

beforeEach(resetJobsForTests);

test('store notifies only on a changed value and stops after unsubscribe', () => {
  const s = createStore({ n: 0 });
  let calls = 0;
  const off = s.subscribe(() => calls++);
  s.set((v) => v);
  assert.equal(calls, 0);
  s.set((v) => ({ n: v.n + 1 }));
  assert.equal(calls, 1);
  assert.equal(s.get().n, 1);
  off();
  s.set((v) => ({ n: v.n + 1 }));
  assert.equal(calls, 1);
});

test('a job runs, then moves to recent with its outcome, newest first', () => {
  const a = startJob('Writing config.lora', 'radio-2', 1000),
    b = startJob('Requesting status', undefined, 2000);
  assert.deepEqual(
    jobStore.get().running.map((j) => [j.label, j.radio, j.state]),
    [
      ['Writing config.lora', 'radio-2', 'running'],
      ['Requesting status', undefined, 'running'],
    ],
  );
  finishJob(a, 'succeeded', undefined, 5000);
  finishJob(b, 'failed', 'timeout', 6000);
  const { running, recent } = jobStore.get();
  assert.equal(running.length, 0);
  assert.deepEqual(
    recent.map((j) => [j.label, j.state, j.message, j.finishedAt]),
    [
      ['Requesting status', 'failed', 'timeout', 6000],
      ['Writing config.lora', 'succeeded', undefined, 5000],
    ],
  );
  // Finishing twice does not duplicate the entry.
  finishJob(a, 'failed');
  assert.equal(jobStore.get().recent.length, 2);
});

test('recent jobs are capped', () => {
  for (let i = 0; i < maxRecentJobs + 5; i++) finishJob(startJob('job ' + i), 'succeeded');
  const { recent } = jobStore.get();
  assert.equal(recent.length, maxRecentJobs);
  assert.equal(recent[0].label, `job ${maxRecentJobs + 4}`);
});

test('runJob records how a job ended and keeps the error', async () => {
  assert.equal(await runJob('ok', 'r', async () => 7), 7);
  await assert.rejects(
    runJob('bad', 'r', async () => {
      throw Error('not connected');
    }),
    /not connected/,
  );
  // Nobody knows whether the radio did these: never a plain failure.
  await assert.rejects(
    runJob('lost', 'r', async () => {
      throw Error('written, unverified');
    }),
  );
  await assert.rejects(
    runJob(
      'own rule',
      'r',
      async () => {
        throw Error('response timeout');
      },
      (error) => error.includes('timeout'),
    ),
  );
  assert.deepEqual(
    jobStore.get().recent.map((j) => [j.label, j.state, j.message]),
    [
      ['own rule', 'unverified', 'response timeout'],
      ['lost', 'unverified', 'written, unverified'],
      ['bad', 'failed', 'not connected'],
      ['ok', 'succeeded', undefined],
    ],
  );
  assert.equal(jobStore.get().running.length, 0);
});

test('jobsSummary names the first running job, its radio and elapsed time', () => {
  assert.equal(jobsSummary([], 0), 'No jobs running');
  startJob('Writing config.position', 'radio-2', 1000);
  assert.equal(jobsSummary(jobStore.get().running, 13400), 'Writing config.position (radio-2) · 12 s');
  startJob('Requesting status', undefined, 2000);
  assert.equal(jobsSummary(jobStore.get().running, 500), 'Writing config.position (radio-2) · 0 s · +1 more');
});
