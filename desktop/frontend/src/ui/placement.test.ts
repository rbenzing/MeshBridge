import test from 'node:test';
import assert from 'node:assert/strict';
import { placeNear, placeAtPoint } from './placement.ts';

const viewport = { width: 1280, height: 800 };

test('below the anchor, aligned to its start, when it fits', () => {
  assert.deepEqual(placeNear({ top: 100, left: 200, width: 120, height: 32 }, { width: 240, height: 200 }, viewport), {
    top: 136,
    left: 200,
    side: 'below',
  });
  assert.deepEqual(
    placeNear({ top: 100, left: 200, width: 120, height: 32 }, { width: 240, height: 200 }, viewport, 'end'),
    { top: 136, left: 80, side: 'below' },
  );
  assert.deepEqual(
    placeNear({ top: 100, left: 200, width: 120, height: 32 }, { width: 240, height: 200 }, viewport, 'center'),
    { top: 136, left: 140, side: 'below' },
  );
});

test('above when there is more room above', () => {
  assert.deepEqual(placeNear({ top: 700, left: 200, width: 120, height: 32 }, { width: 240, height: 200 }, viewport), {
    top: 496,
    left: 200,
    side: 'above',
  });
});

test('kept 8 px inside the viewport', () => {
  assert.deepEqual(placeNear({ top: 100, left: 1250, width: 20, height: 20 }, { width: 240, height: 100 }, viewport), {
    top: 124,
    left: 1032,
    side: 'below',
  });
  assert.deepEqual(
    placeNear({ top: 100, left: 2, width: 20, height: 20 }, { width: 240, height: 100 }, viewport, 'end'),
    { top: 124, left: 8, side: 'below' },
  );
  // Taller than either side: below (the larger side) and clamped.
  assert.deepEqual(placeNear({ top: 390, left: 10, width: 20, height: 20 }, { width: 100, height: 900 }, viewport), {
    top: 8,
    left: 10,
    side: 'below',
  });
});

test('at a pointer position', () => {
  assert.deepEqual(placeAtPoint(600, 300, { width: 200, height: 150 }, viewport), {
    top: 300,
    left: 600,
    side: 'below',
  });
  assert.deepEqual(placeAtPoint(1270, 790, { width: 200, height: 150 }, viewport), {
    top: 640,
    left: 1072,
    side: 'above',
  });
});
