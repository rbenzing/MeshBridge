import test from 'node:test';
import assert from 'node:assert/strict';
import { visibleTabs } from './tabsLayout.ts';

test('all tabs show when they fit', () => {
  assert.deepEqual(visibleTabs([80, 80, 80], 300, 60, 0), [0, 1, 2]);
});
test('the rest moves into More, keeping the selected tab visible', () => {
  assert.deepEqual(visibleTabs([80, 80, 80, 80, 80], 300, 60, 0), [0, 1, 2]);
  assert.deepEqual(visibleTabs([80, 80, 80, 80, 80], 300, 60, 4), [0, 1, 4]);
  assert.deepEqual(visibleTabs([80, 80, 200, 80, 80], 300, 60, 2), [2]);
  assert.deepEqual(visibleTabs([80, 80, 120, 80, 80], 300, 60, 2), [0, 2]);
  assert.deepEqual(visibleTabs([400, 80], 300, 60, 1), [1]);
});
