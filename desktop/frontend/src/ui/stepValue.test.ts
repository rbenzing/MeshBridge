import test from 'node:test';
import assert from 'node:assert/strict';
import { stepValue } from './stepValue.ts';

test('Up/Down step within the bounds, Shift ×10', () => {
  assert.equal(stepValue('3', 1, { min: 1, max: 7 }), '4');
  assert.equal(stepValue('7', 1, { min: 1, max: 7 }), '7');
  assert.equal(stepValue('1', -1, { min: 1, max: 7 }), '1');
  assert.equal(stepValue('3', 1, { min: 1, max: 70, big: true }), '13');
  assert.equal(stepValue('65', 1, { min: 1, max: 70, big: true }), '70');
  assert.equal(stepValue('0.5', 1, { step: 0.25 }), '0.75');
});

test('empty or invalid text starts at the minimum (or 0)', () => {
  assert.equal(stepValue('', 1, { min: 1, max: 7 }), '1');
  assert.equal(stepValue('abc', -1, { min: 3 }), '3');
  assert.equal(stepValue('', 1, {}), '0');
  assert.equal(stepValue('99', 1, { max: 7 }), '7');
});
