import { test } from 'node:test';
import assert from 'node:assert/strict';
import { seconds, meshtasticId, freshnessOf, exportProblem } from './contract.ts';

test('times: RFC 3339 to seconds; Go zero time and garbage are "never"', () => {
  assert.equal(seconds('2026-12-10T14:03:00.123Z'), Date.UTC(2026, 11, 10, 14, 3, 0, 123) / 1000);
  assert.equal(seconds('0001-01-01T00:00:00Z'), undefined);
  assert.equal(seconds('not a time'), undefined);
  assert.equal(seconds(undefined), undefined);
  assert.equal(
    freshnessOf({ node: '!0badc0de', firmware: 'meshtastic', lastHeard: '0001-01-01T00:00:00Z', stale: true }),
    'unknown',
  );
  assert.equal(
    freshnessOf({ node: '!0badc0de', firmware: 'meshtastic', lastHeard: '2026-12-10T14:03:00Z', stale: true }),
    'stale',
  );
  assert.equal(
    freshnessOf({ node: '!0badc0de', firmware: 'meshtastic', lastHeard: '2026-12-10T14:03:00Z', stale: false }),
    'recent',
  );
});
test('Meshtastic identity form', () => {
  assert.equal(meshtasticId(0x12345678), '!12345678');
  assert.equal(meshtasticId(0x0d15ea5e), '!0d15ea5e');
  assert.equal(meshtasticId(0xfffffffe), '!fffffffe');
});
test('export rules follow the API: positions need the location opt-in; KML has no telemetry', () => {
  assert.match(exportProblem('positions', 'geojson', false), /Include location/);
  assert.equal(exportProblem('positions', 'kml', true), '');
  assert.match(exportProblem('telemetry', 'kml', false), /KML/);
  assert.equal(exportProblem('telemetry', 'csv', false), '');
  assert.equal(exportProblem('nodes', 'kml', false), '');
});
