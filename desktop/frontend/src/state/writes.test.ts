import test from 'node:test';
import assert from 'node:assert/strict';
import { addNotices, beginApply, clearNotice, clearNotices, endApply, writesOf } from './writes.ts';

test('write state is kept per radio and is stable while nothing changes', () => {
  assert.equal(writesOf('a'), writesOf('a'));
  beginApply('a');
  assert.equal(writesOf('a').applying, true);
  assert.equal(writesOf('b').applying, false);
  endApply('a');
  assert.deepEqual([writesOf('a').applying, writesOf('a').finished], [false, 1]);
});

test('notices stay through later applies until they are cleared', () => {
  addNotices('c', {
    'mt:config.position': { state: 'unverified', message: 'm' },
    'mt:owner': { state: 'failed', message: 'n' },
  });
  beginApply('c');
  endApply('c');
  assert.deepEqual(Object.keys(writesOf('c').notices), ['mt:config.position', 'mt:owner']);
  clearNotice('c', 'mt:owner');
  assert.deepEqual(Object.keys(writesOf('c').notices), ['mt:config.position']);
  clearNotices('c');
  assert.deepEqual(writesOf('c').notices, {});
  assert.equal(writesOf('c').finished, 1);
});
