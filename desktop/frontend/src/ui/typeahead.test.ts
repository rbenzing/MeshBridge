import test from 'node:test';
import assert from 'node:assert/strict';
import { createTypeahead, isTypeaheadKey } from './typeahead.ts';

test('single characters cycle through matching items; quick typing extends the search', () => {
  let t = 0;
  const find = createTypeahead(() => t);
  const labels = ['Base station', 'Beacon', 'Demo peer', 'Distant node'];
  assert.equal(find('b', labels, 0), 1);
  t += 1000;
  assert.equal(find('b', labels, 1), 0);
  t += 1000;
  assert.equal(find('d', labels, 0), 2);
  t += 100;
  assert.equal(find('i', labels, 2), 3);
  t += 1000;
  assert.equal(find('x', labels, 0), -1);
  t += 1000;
  // The same character typed quickly keeps cycling.
  assert.equal(find('d', labels, 0), 2);
  t += 100;
  assert.equal(find('d', labels, 2), 3);
  t += 100;
  assert.equal(find('d', labels, 3), 2);
  assert.equal(find('b', [], -1), -1);
});

test('only plain printable keys feed type-ahead', () => {
  const k = (key: string, mod = {}) => isTypeaheadKey({ key, ctrlKey: false, altKey: false, metaKey: false, ...mod });
  assert.equal(k('a'), true);
  assert.equal(k('ArrowDown'), false);
  assert.equal(k(' '), false);
  assert.equal(k('a', { ctrlKey: true }), false);
});
