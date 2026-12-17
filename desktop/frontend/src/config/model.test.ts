// The MeshCore companion answers one request at a time, so the page's requests to one radio must not overlap.
import test from 'node:test';
import assert from 'node:assert/strict';
import { inTurn } from './model.ts';

test('requests to one radio run one after another, also after a failure; other radios do not wait', async () => {
  const log: string[] = [];
  let release = () => {};
  const held = new Promise<void>((done) => (release = done));
  const first = inTurn('a', async () => {
    log.push('first starts');
    await held;
    log.push('first fails');
    throw Error('radio busy');
  });
  const second = inTurn('a', async () => {
    log.push('second');
    return 2;
  });
  const other = inTurn('b', async () => {
    log.push('other radio');
  });
  await other;
  assert.deepEqual(log, ['first starts', 'other radio']);
  release();
  await assert.rejects(first, /radio busy/);
  assert.equal(await second, 2);
  assert.deepEqual(log, ['first starts', 'other radio', 'first fails', 'second']);
});
