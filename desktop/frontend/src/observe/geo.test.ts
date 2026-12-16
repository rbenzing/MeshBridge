// Unit tests for the pure geometry helpers (node --test; Node strips the TypeScript types).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  validCoordinate,
  distanceMetres,
  trailSegments,
  seriesRuns,
  formatDistance,
  precisionRadiusMetres,
  circleRing,
} from './geo.ts';

test('Meshtastic precision bits give the documented uncertainty', () => {
  assert.equal(precisionRadiusMetres(32), undefined);
  assert.equal(precisionRadiusMetres(undefined), undefined);
  const r = precisionRadiusMetres(13)!;
  assert.ok(r > 2800 && r < 3000, `13 bits ${r}`); // ≈2.9 km
  const ring = circleRing(-16.5, 179.95, r);
  assert.equal(ring.length, 49);
  assert.deepEqual(ring[0], ring[ring.length - 1]);
});

test('invalid, out-of-range and 0,0 coordinates are not drawable', () => {
  assert.equal(validCoordinate(45, 7), true);
  assert.equal(validCoordinate(-90, -180), true);
  for (const [lat, lon] of [
    [95, 0],
    [0, 181],
    [NaN, 1],
    [1, Infinity],
    [0, 0],
    ['1', 2],
    [null, null],
  ])
    assert.equal(validCoordinate(lat, lon), false, `${lat},${lon}`);
});

test('great-circle distance is short across the antimeridian and correct at known points', () => {
  const d = distanceMetres(0.001, 179.995, 0.001, -179.995);
  assert.ok(d > 1100 && d < 1125, `dateline ${d}`);
  assert.equal(formatDistance(d), '1.11 km');
  // London–Paris ≈ 343.5 km (haversine on the mean Earth radius).
  const lp = distanceMetres(51.5074, -0.1278, 48.8566, 2.3522);
  assert.ok(Math.abs(lp - 343_500) < 1500, `London-Paris ${lp}`);
  assert.ok(Math.abs(distanceMetres(90, 0, -90, 0) - Math.PI * 6371008.8) < 1);
});

test('trails crossing the antimeridian stay continuous; invalid fixes split the trail', () => {
  const segs = trailSegments([
    { lat: 0, lon: 179.9 },
    { lat: 0.1, lon: 179.99 },
    { lat: 0.2, lon: -179.95 },
    { lat: 0, lon: 0 },
    { lat: 1, lon: -179.9 },
    { lat: 95, lon: 1 },
    { lat: 1.1, lon: -179.8 },
  ]);
  assert.equal(segs.length, 3);
  assert.deepEqual(
    segs[0].map((p) => p[0]),
    [179.9, 179.99, 180.05],
  ); // unwrapped: no 360° jump
  assert.deepEqual(segs[1], [[-179.9, 1]]);
  assert.deepEqual(segs[2], [[-179.8, 1.1]]);
});

test('telemetry runs break at missing samples and at time gaps', () => {
  const pts = [
    { t: 0, v: 1 },
    { t: 10, v: 2 },
    { t: 20, v: null },
    { t: 30, v: 3 },
    { t: 40, v: 4 },
    { t: 500, v: 5 },
  ];
  assert.deepEqual(
    seriesRuns(pts).map((r) => r.map((p) => p.t)),
    [[0, 10], [30, 40], [500]],
  );
});
