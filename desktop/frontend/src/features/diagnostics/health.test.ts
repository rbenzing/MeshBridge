import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { companionReadings, meshtasticReadings } from './health.ts';

test('a companion’s counters have plain labels', () => {
  const go = readFileSync(new URL('../../../../../internal/protocol/meshcore/local_admin.go', import.meta.url), 'utf8');
  const struct = /type PacketStats struct \{([\s\S]+?)\n\}/.exec(go)![1];
  const names = [...struct.matchAll(/json:"(\w+)"/g)].map((m) => m[1]);
  assert.equal(names.length, 7);
  const rows = companionReadings({
    batteryMV: 4100,
    storageUsedKB: 120,
    storageTotalKB: 1404,
    core: { batteryMV: 4100, uptimeSecs: 3700, errFlags: 0, queueLen: 0 },
    radio: { noiseFloor: -110, lastRssi: -60, lastSnr: 9.5, txAirSecs: 5, rxAirSecs: 70 },
    packets: Object.fromEntries(names.map((n) => [n, 3])),
  });
  assert.equal(rows.length, 2 + 5 + 1 + 1 + 1 + names.length);
  for (const { label } of rows) assert.match(label, /^[A-Z]/, label);
  assert.deepEqual(rows[1], { label: 'Storage', value: '120 of 1,404 KB used' });
  assert.deepEqual(companionReadings({ batteryMV: 3900 }), [{ label: 'Battery', value: '3.90 V' }]);
});

test('Meshtastic metrics show what was reported, and external power', () => {
  assert.deepEqual(meshtasticReadings({ battery: 101, voltage: 4.156, uptime: 60 }), [
    { label: 'Battery', value: 'External power' },
    { label: 'Voltage', value: '4.16 V' },
    { label: 'Running for', value: '1 min' },
  ]);
  assert.deepEqual(meshtasticReadings({}), []);
});
