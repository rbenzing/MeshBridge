import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { duration, telemetryReadings, undecodedNote, volts } from './format.ts';

test('durations use the two largest units', () => {
  assert.deepEqual([0, 59, 60, 725, 3600, 97200, 90061].map(duration), [
    '0 s',
    '59 s',
    '1 min',
    '12 min 5 s',
    '1 h',
    '1 d 3 h',
    '1 d 1 h',
  ]);
  assert.equal(volts(4120), '4.12 V');
});

const record = (name: string, values: number[], channel = 1) => ({ channel, type: 0, name, values });

test('telemetry has a label and unit, and names the channel only when a kind repeats', () => {
  assert.deepEqual(
    telemetryReadings({
      records: [record('voltage', [4.12]), record('temperature', [21.5]), record('temperature', [19], 2)],
      undecoded: 0,
    }),
    [
      { label: 'Voltage', value: '4.12 V' },
      { label: 'Temperature (channel 1)', value: '21.5 °C' },
      { label: 'Temperature (channel 2)', value: '19 °C' },
    ],
  );
  assert.deepEqual(telemetryReadings({ records: [record('gps', [12.5, -45.25, 30])], undecoded: 0 }), [
    { label: 'Position', value: '12.5, -45.25 · 30 m' },
  ]);
  assert.deepEqual(telemetryReadings({ records: null, undecoded: 1 }), []);
  assert.match(undecodedNote(1), /^1 reading came/);
  assert.equal(undecodedNote(0), '');
});

test('every reading the backend decodes has a plain label', () => {
  const go = readFileSync(new URL('../../../../internal/protocol/meshcore/telemetry.go', import.meta.url), 'utf8');
  const names = [...go.matchAll(/^\t\d+:\s+\{"(\w+)"/gm)].map((m) => m[1]);
  assert.ok(names.length > 20, `only ${names.length} types found`);
  for (const name of names)
    assert.notEqual(telemetryReadings({ records: [record(name, [1, 2, 3])], undecoded: 0 })[0].label, name, name);
});
