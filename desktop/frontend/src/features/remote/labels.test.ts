import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { statusReadings } from '../format.ts';
import { accessLabels, plainReason, remoteLabel, remoteLabels } from './labels.ts';

// The backend's own lists: a setting, status field or reason added there needs words here.
const go = readFileSync(new URL('../../../../../internal/protocol/meshcore/remote.go', import.meta.url), 'utf8');

test('every remote setting has a label and help, and every choice has words', () => {
  const specs = [...go.matchAll(/^\t\{Name: "([^"]+)", Roles: .*$/gm)];
  assert.ok(specs.length > 25, `only ${specs.length} settings found`);
  assert.deepEqual(specs.map((m) => m[1]).sort(), Object.keys(remoteLabels).sort());
  for (const [line, name] of specs) {
    const { label, help, options } = remoteLabel(name);
    assert.ok(label !== name && help, name);
    const choices = line.includes('Kind: "onoff"')
      ? ['on', 'off']
      : [...(/Options: \[\]string\{([^}]+)\}/.exec(line)?.[1].matchAll(/"([^"]+)"/g) ?? [])].map((m) => m[1]);
    assert.deepEqual(Object.keys(options ?? {}).sort(), choices.sort(), name);
  }
});

test('every status field has a label', () => {
  const struct = /type RemoteStatus struct \{([\s\S]+?)\n\}/.exec(go)![1];
  const fields = [...struct.matchAll(/json:"(\w+)/g)].map((m) => m[1]).filter((f) => f !== 'role');
  assert.ok(fields.length > 15);
  const rows = statusReadings({ role: 'repeater', ...Object.fromEntries(fields.map((f) => [f, 1])) });
  assert.equal(rows.length, fields.length);
  for (const { label } of rows) assert.ok(!fields.includes(label), label);
  assert.deepEqual(statusReadings({ batteryMV: 3900, uptimeSecs: 7260, errEvents: 0 }), [
    { label: 'Battery', value: '3.90 V' },
    { label: 'Running for', value: '2 h 1 min' },
    { label: 'Error flags', value: 'None' },
  ]);
});

test('every reason and access level of the backend has plain words', () => {
  const reasons = [...go.matchAll(/\.Reason = "([^"]+)"/g)].map((m) => m[1]);
  assert.ok(reasons.length >= 8);
  for (const r of reasons) assert.notEqual(plainReason(r), r, r);
  const levels = [.../access := \[\.\.\.\]string\{([^}]+)\}/.exec(go)![1].matchAll(/"([^"]+)"/g)].map((m) => m[1]);
  for (const l of [...levels, 'unknown']) assert.ok(accessLabels[l], l);
});
