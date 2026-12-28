import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { validateStyleMin } from '@maplibre/maplibre-gl-style-spec';

// Written by TestStyleFixture in internal/maps, which fails when the file is out of date.
const style = JSON.parse(readFileSync(new URL('./basemap-style.json', import.meta.url), 'utf8'));

test('the map style of the backend is valid for MapLibre', () => {
  assert.deepEqual(
    validateStyleMin(style).map((e) => e.message),
    [],
  );
});

test('the validator finds a mistake in an expression', () => {
  const broken = structuredClone(style);
  broken.layers.find((l: { id: string }) => l.id === 'roads-line').paint['line-width'] = ['interpolate', 1];
  assert.notEqual(validateStyleMin(broken).length, 0);
});
