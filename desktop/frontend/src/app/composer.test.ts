import test from 'node:test';
import assert from 'node:assert/strict';
import { clearIfUnchanged } from './composer.ts';

test('clearIfUnchanged clears the sent text and keeps text typed during the send', () => {
  assert.equal(clearIfUnchanged('hello')('hello'), '');
  assert.equal(clearIfUnchanged('hello')('next message'), 'next message');
  assert.equal(clearIfUnchanged('hello')(''), '');
});
