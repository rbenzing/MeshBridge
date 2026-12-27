import { test } from 'node:test';
import assert from 'node:assert/strict';
import type { RemoteSetting } from '../../bridge/types.ts';
import { passwordProblem, remoteValue, splitRadio, valueProblem } from './values.ts';

const spec = (kind: string, more: Partial<RemoteSetting> = {}): RemoteSetting => ({
  name: 'x',
  roles: [],
  writable: true,
  kind,
  ...more,
});

test('values show their unit or option word', () => {
  assert.equal(remoteValue('advert.interval', '120'), '120 min');
  assert.equal(remoteValue('advert.loc', 'prefs'), 'Stored location');
  assert.equal(remoteValue('radio', '910.525024,62.5,7,5'), '910.525 MHz · 62.5 kHz · SF 7 · CR 5');
  assert.equal(remoteValue('radio', 'unexpected'), 'unexpected');
  assert.equal(remoteValue('owner.info', ''), 'Empty');
});

test('numbers are checked as the backend does', () => {
  const interval = spec('int', { min: 60, max: 240, step: 2, zeroAllowed: true });
  for (const v of ['60', '240', '0']) assert.equal(valueProblem(interval, v), '', v);
  for (const v of ['', 'x', '1e2', '58', '242', '61', '60.5']) assert.notEqual(valueProblem(interval, v), '', v);
  // The backend leaves out bounds that are 0.
  assert.equal(valueProblem(spec('decimal', { max: 9 }), '0'), '');
  assert.notEqual(valueProblem(spec('decimal', { max: 9 }), '-1'), '');
  assert.equal(valueProblem(spec('int', { min: -9, max: 22, step: 1 }), '-9'), '');
  assert.equal(valueProblem(spec('coordinate', { max: 90 }), '-45.25'), '');
  assert.notEqual(valueProblem(spec('coordinate', { max: 90 }), '90.1'), '');
});

test('text and the radio setting are checked', () => {
  const name = spec('text', { name: 'name', max: 31 });
  assert.equal(valueProblem(name, 'Hill top'), '');
  for (const v of ['', ' a', 'a:b', 'é'.repeat(16)]) assert.notEqual(valueProblem(name, v), '', v);
  assert.equal(valueProblem(spec('text', { max: 119 }), 'a:b'), '', 'only names exclude characters');
  assert.deepEqual(splitRadio('915.0,250,11,5'), ['915', '250', '11', '5']);
  assert.equal(valueProblem(spec('radio'), '915.0,250,11,5'), '');
  assert.notEqual(valueProblem(spec('radio'), ',250,11,5'), '');
});

test('only the read-only password may be empty', () => {
  assert.equal(passwordProblem('read-only', ''), '');
  assert.notEqual(passwordProblem('guest', ''), '');
  assert.equal(passwordProblem('admin', 'x'.repeat(15)), '');
  assert.notEqual(passwordProblem('admin', 'é'.repeat(8)), '');
  assert.notEqual(passwordProblem('admin', ' x'), '');
});
