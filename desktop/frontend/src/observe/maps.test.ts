import assert from 'node:assert/strict';
import test from 'node:test';
import type { MapPackage } from './contract.ts';
import { mapChoices, openingView } from './maps.ts';

const pkg = (
  id: string,
  bounds: MapPackage['bounds'],
  maxZoom: number,
  attribution = '© OpenStreetMap',
): MapPackage => ({
  id,
  name: id,
  kind: 'vector',
  format: 'mvt',
  minZoom: 0,
  maxZoom,
  bounds,
  center: [1, 2, 0],
  attribution,
  sizeBytes: 1,
  importedAt: '2026-12-28T00:00:00Z',
});
const usa = pkg('usa', [-125, 24.4, -66.9, 49.4], 9),
  florida = pkg('florida', [-87.7, 24.4, -79.9, 31.1], 14);

test('a single map is the only choice', () => {
  assert.deepEqual(mapChoices([]), []);
  assert.deepEqual(mapChoices([usa]), [usa]);
});

test('several maps are shown as one first, and each can be chosen', () => {
  const [all, ...rest] = mapChoices([florida, usa]);
  assert.deepEqual(rest, [florida, usa]);
  // Without a center the map opens on everything there is.
  assert.deepEqual(all, {
    id: 'florida,usa',
    name: 'All maps',
    bounds: [-125, 24.4, -66.9, 49.4],
    maxZoom: 14,
    attribution: '© OpenStreetMap',
  });
});

test('a map that does not know its extent does not move the view', () => {
  const lost = pkg('lost', [0, 0, 0, 0], 3);
  assert.deepEqual(mapChoices([florida, lost])[0].bounds, florida.bounds);
  assert.deepEqual(mapChoices([lost, { ...lost, id: 'b' }])[0].bounds, [-180, -85, 180, 85]);
});

test('the makers of all maps are named once, and a missing one is not hidden', () => {
  const unnamed = pkg('survey', [0, 0, 1, 1], 3, '');
  assert.equal(
    mapChoices([florida, usa, unnamed])[0].attribution,
    '© OpenStreetMap, a file that does not say who made it',
  );
  assert.equal(mapChoices([unnamed, { ...unnamed, id: 'b' }])[0].attribution, '');
});

test('a map opens where its maker wants, else on its own area instead of the whole world', () => {
  assert.deepEqual(openingView({ ...florida, center: [-82, 27, 7] }), { center: [-82, 27], zoom: 7 });
  assert.deepEqual(openingView(florida), { bounds: florida.bounds }); // center at zoom 0
  assert.deepEqual(openingView({ ...florida, center: undefined }), { bounds: florida.bounds });
  assert.deepEqual(openingView({ ...florida, bounds: [0, 0, 0, 0] }), { bounds: [-180, -85, 180, 85] });
});
