// MeshCore write units (docs/ux/05-modes-onboarding-config.md §3.1): what each section shows, what a write sends, and
// what may not be sent. Request bodies follow docs/MESHCORE.md.
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  applyCore,
  clockDifference,
  coreErrors,
  coreOrder,
  readSection,
  repeatRanges,
  syncClock,
  type Companion,
} from './meshcore.ts';
import { PartlyApplied, type Request } from '../apply.ts';
import { baselineOf, type SettingsSection } from '../section.ts';
import { newDraft, withEdit, withSecret, type Draft } from '../../state/drafts.ts';
import { meshcoreCatalog } from '../catalog/meshcore.ts';
import { meshcoreLayout } from '../catalog/layout.ts';
import { sectionRows } from '../rows.ts';
import type { CoreCapabilities, DeviceSettings } from '../../bridge/types.ts';

const companion: Companion = { identity: 'aa11', version: 14 };
const device = (over: Partial<DeviceSettings> = {}): DeviceSettings => ({
  self: {
    key: 'aa11',
    name: 'Base',
    frequency: 910.525,
    sf: 7,
    maxPower: 20,
    policy: { multiAck: 0, location: 0, telemetry: 0b100110, manualContacts: 0 },
  },
  clock: 1000,
  position: { latE6: 12500000, lonE6: -45250001 },
  rf: { frequencyKHz: 910525, bandwidthHz: 62500, sf: 7, cr: 5, power: 20 },
  ...over,
});
const caps = { version: 14, known: true, tuning: true, autoAdd: true, customVars: true, clientRepeat: true };
const answers: Record<string, unknown> = {
  'meshcore/device': device(),
  'meshcore/capabilities': caps as CoreCapabilities,
  'meshcore/tuning': { rxDelayBaseMilli: 0, airtimeFactorMilli: 1000 },
  'meshcore/autoadd': { flags: 0b00101, maxHops: 3 },
  'meshcore/customvars': [
    { name: 'gps', value: '0' },
    { name: 'gps_interval', value: '60' },
  ],
  'meshcore/radio-options': {
    clientRepeat: false,
    pathHashMode: 0,
    repeatFrequencies: [
      { lowerKHz: 433000, upperKHz: 433000 },
      { lowerKHz: 869400, upperKHz: 869650 },
    ],
  },
  'meshcore/channel?index=0': { index: 0, name: 'Public', keyConfigured: true, revision: 'r0' },
  'meshcore/channel?index=1': { index: 1, name: 'Team', keyConfigured: true, revision: 'r1' },
  'meshcore/channel?index=2': { index: 2, name: '', keyConfigured: false, revision: 'r2' },
};
type Sent = [route: string, body: Record<string, unknown>];
/** Answers like the bridge and records every write. `writes` overrides the answer of a write route. */
function radio(over: Record<string, unknown> = {}, writes: Record<string, (body: never) => unknown> = {}) {
  const sent: Sent[] = [];
  const all = { ...answers, ...over };
  const request = (async (route: string, body?: unknown) => {
    if (body === undefined) {
      assert.ok(route in all, `unexpected read ${route}`);
      return all[route];
    }
    sent.push([route, body as Record<string, unknown>]);
    return writes[route] ? writes[route](body as never) : all[route.replace('/set', '')];
  }) as Request;
  return { request, sent };
}
const read = (section: string, over = {}, as = companion) => readSection(radio(over).request, as, section);
const values = (s: SettingsSection) => Object.fromEntries(s.fields.map((f) => [f.path, f.value]));
const draftOf = (s: SettingsSection, edits: Record<string, unknown>): Draft =>
  Object.entries(edits).reduce((d, [path, v]) => withEdit(d, path, v), newDraft(baselineOf(s)));
const apply = (request: Request, s: SettingsSection, d: Draft) => applyCore(request, companion, s, d, (p) => `<${p}>`);
async function bodyOf(section: string, edits: Record<string, unknown>, over: Record<string, unknown> = {}) {
  const s = await read(section),
    r = radio(over);
  await apply(r.request, s, draftOf(s, edits));
  assert.equal(r.sent.length, 1);
  return r.sent[0];
}

test('device sections show the radio’s values in the units people use', async () => {
  assert.deepEqual(values(await read('name')), { name: 'Base' });
  assert.deepEqual(values(await read('position')), { lat: 12.5, lon: -45.250001 });
  assert.deepEqual(values(await read('modem')), { frequency: 910.525, bandwidth: '62500', sf: '7', cr: '5' });
  assert.deepEqual(values(await read('policy')), {
    manualContacts: false,
    location: false,
    telemetryBase: '2',
    telemetryLocation: '1',
    multiAck: false,
  });
  assert.equal((await read('power')).fields[0].max, 20, 'the board’s limit');
  const strong = device();
  strong.self.maxPower = 30;
  assert.equal((await read('power', { 'meshcore/device': strong })).fields[0].max, 22, 'the firmware’s limit');
});

test('a value outside the usual choices stays visible and is not offered as a new one', async () => {
  const odd = device({ rf: { ...device().rf, bandwidthHz: 41670 } });
  const bandwidth = (await read('modem', { 'meshcore/device': odd })).fields.find((f) => f.path === 'bandwidth')!;
  assert.equal(bandwidth.value, '41670');
  assert.deepEqual(
    bandwidth.options!.filter((o) => !o.allowed).map((o) => o.name),
    ['41670'],
  );
});

test('settings the firmware is too old for say so', async () => {
  const old = (version: number) => ({ identity: 'aa11', version });
  assert.match((await read('policy', {}, old(3))).unavailable!, /protocol 4 or later.*has protocol 3/);
  const policy = await read('policy', {}, old(4));
  assert.deepEqual(
    policy.fields.filter((f) => f.unavailable).map((f) => f.path),
    ['location', 'telemetryBase', 'telemetryLocation', 'multiAck'],
  );
  for (const [section, flag, min] of [
    ['tuning', 'tuning', 7],
    ['autoadd', 'autoAdd', 9],
    ['vars', 'customVars', 5],
    ['repeat', 'clientRepeat', 9],
  ] as const) {
    const s = await read(section, { 'meshcore/capabilities': { ...caps, version: 3, [flag]: false } });
    assert.match(s.unavailable!, new RegExp(`protocol ${min} or later`), section);
    assert.deepEqual(s.fields, []);
  }
  const unknown = await read('tuning', { 'meshcore/capabilities': { ...caps, version: 15, known: false } });
  assert.match(unknown.unavailable!, /has not been checked with this radio’s firmware/);
});

test('values MeshBridge does not know switch a section off instead of being overwritten', async () => {
  const odd = device();
  odd.self.policy = { ...odd.self.policy, telemetry: 0b11 };
  assert.match((await read('policy', { 'meshcore/device': odd })).unavailable!, /does not know/);
  assert.match((await read('autoadd', { 'meshcore/autoadd': { flags: 64, maxHops: 0 } })).unavailable!, /not know/);
  assert.match((await read('vars', { 'meshcore/customvars': null })).unavailable!, /no custom variables/);
});

test('the name is renamed against the name that was read', async () => {
  const other = device();
  other.self = { ...other.self, name: 'Renamed elsewhere' };
  assert.deepEqual(await bodyOf('name', { name: 'Hilltop' }, { 'meshcore/device': other }), [
    'meshcore/device/set',
    { identity: 'aa11', expectedName: 'Base', name: 'Hilltop', syncClock: false, confirm: true },
  ]);
});

test('position is sent in millionths of a degree, with the position that was read', async () => {
  const [, body] = await bodyOf('position', { lat: 52.379189 });
  assert.deepEqual(body.position, { latE6: 52379189, lonE6: -45250001 });
  assert.deepEqual(body.expectedPosition, { latE6: 12500000, lonE6: -45250001 });
  assert.equal(body.name, '');
});

test('modem and power edited together: each write expects what the other one left behind', async () => {
  const modem = await read('modem'),
    power = await read('power');
  const [, first] = await bodyOf('modem', { frequency: 915.125, sf: '9' });
  assert.deepEqual(first.rf, { frequencyKHz: 915125, bandwidthHz: 62500, sf: 9, cr: 5, power: 20 });
  assert.deepEqual(first.expectedRF, { frequencyKHz: 910525, bandwidthHz: 62500, sf: 7, cr: 5, power: 20 });
  assert.equal(modem.local, power.local);
  const now = device({ rf: first.rf as DeviceSettings['rf'] });
  const [, second] = await bodyOf('power', { power: 10 }, { 'meshcore/device': now });
  assert.deepEqual(second.expectedRF, now.rf);
  assert.deepEqual(second.rf, { ...now.rf, power: 10 });
});

test('a modem value that changed on the radio meanwhile is still refused by the server', async () => {
  const now = device({ rf: { ...device().rf, sf: 11 } });
  const [, body] = await bodyOf('modem', { cr: '8' }, { 'meshcore/device': now });
  assert.equal((body.expectedRF as { sf: number }).sf, 7, 'expects what was read, not what is there now');
});

test('the policy keeps the mode for environment readings, which has no row', async () => {
  const [, body] = await bodyOf('policy', { manualContacts: true, telemetryBase: '0', telemetryLocation: '2' });
  assert.deepEqual(body.policy, { manualContacts: 1, location: 0, telemetry: 0b101000, multiAck: 0 });
  assert.deepEqual(body.expectedPolicy, device().self.policy);
});

test('tuning and automatic contact add send the whole record with the one that was read', async () => {
  const base = { identity: 'aa11', confirm: true };
  assert.deepEqual(await bodyOf('tuning', { airtimeFactor: 2.5 }), [
    'meshcore/tuning/set',
    {
      ...base,
      expected: { rxDelayBaseMilli: 0, airtimeFactorMilli: 1000 },
      tuning: { rxDelayBaseMilli: 0, airtimeFactorMilli: 2500 },
    },
  ]);
  assert.deepEqual(await bodyOf('autoadd', { chat: true, overwrite: false, maxHops: 5 }), [
    'meshcore/autoadd/set',
    { ...base, expected: { flags: 5, maxHops: 3 }, config: { flags: 6, maxHops: 5 } },
  ]);
});

test('protocol 9 has no hop limit, so none is sent', async () => {
  const over = { 'meshcore/autoadd': { flags: 0 } },
    s = await read('autoadd', over),
    r = radio(over);
  assert.ok(!s.fields.some((f) => f.path === 'maxHops'));
  await apply(r.request, s, draftOf(s, { sensor: true }));
  assert.deepEqual(r.sent[0][1].config, { flags: 16 });
});

test('repeat options and custom variables go one per request', async () => {
  const repeat = await read('repeat'),
    r = radio();
  await apply(r.request, repeat, draftOf(repeat, { clientRepeat: true, pathHashMode: '1' }));
  const base = { identity: 'aa11', confirm: true };
  assert.deepEqual(
    r.sent.map(([, body]) => body),
    [
      { ...base, clientRepeat: true, expectedClientRepeat: false },
      { ...base, pathHashMode: 1, expectedPathHashMode: 0 },
    ],
  );
  const [route, body] = await bodyOf('vars', { gps: '1' });
  assert.equal(route, 'meshcore/customvars/set');
  assert.deepEqual(body, { ...base, name: 'gps', expected: '0', value: '1' });
});

test('a failure after the first setting says what was applied and sends nothing more', async () => {
  const s = await read('vars');
  let calls = 0;
  const r = radio(
    {},
    {
      'meshcore/customvars/set': () => {
        if (++calls === 2) throw Error('radio rejected custom variable');
        return answers['meshcore/customvars'];
      },
    },
  );
  await assert.rejects(apply(r.request, s, draftOf(s, { gps: '1', gps_interval: '30' })), (e: unknown) => {
    assert.ok(e instanceof PartlyApplied);
    assert.deepEqual([e.message, e.applied], ['radio rejected custom variable', ['<gps>']]);
    return true;
  });
  const first = radio({}, { 'meshcore/customvars/set': () => Promise.reject(Error('radio busy')) });
  await assert.rejects(
    apply(first.request, s, draftOf(s, { gps: '1', gps_interval: '30' })),
    (e: unknown) => e instanceof Error && !(e instanceof PartlyApplied),
  );
  assert.equal(first.sent.length, 1);
});

const key = '00112233445566778899aabbccddeeff';
test('a channel write needs its key, also for a rename', async () => {
  const s = await read('channel.1');
  const renamed = draftOf(s, { name: 'Crew' });
  assert.match(coreErrors(s, renamed).secret, /needs it with every change/);
  assert.match(coreErrors(s, withSecret(renamed, 'secret', 'abc')).secret, /enter 32 characters/);
  assert.match(coreErrors(s, withSecret(renamed, 'secret', '0'.repeat(32))).secret, /only zeros/);
  const ready = withSecret(renamed, 'secret', key);
  assert.deepEqual(coreErrors(s, ready), {});
  const r = radio(
    {},
    { 'meshcore/channel/set': () => ({ index: 1, name: 'Crew', keyConfigured: true, revision: 'r9' }) },
  );
  const after = await apply(r.request, s, ready);
  assert.deepEqual(r.sent[0][1], {
    identity: 'aa11',
    confirm: true,
    index: 1,
    expectedName: 'Team',
    revision: 'r1',
    name: 'Crew',
    secret: key,
    delete: false,
  });
  assert.equal(after.revision, 'r9');
  assert.ok(!JSON.stringify(after).includes(key), 'the key is not kept in the read-back');
});

test('a new channel needs a name as well; an untouched one has no errors', async () => {
  const s = await read('channel.2');
  assert.deepEqual(coreErrors(s, newDraft(baselineOf(s))), {});
  const keyOnly = withSecret(newDraft(baselineOf(s)), 'secret', key);
  assert.deepEqual(Object.keys(coreErrors(s, keyOnly)), ['name']);
  assert.ok(!s.fields.some((f) => f.path === 'delete'), 'an empty slot cannot be deleted');
});

test('deleting a channel sends neither its name nor a key; the primary channel cannot be deleted', async () => {
  const s = await read('channel.1'),
    d = draftOf(s, { name: 'Half typed', delete: true });
  assert.deepEqual(coreErrors(s, d), {});
  const r = radio({}, { 'meshcore/channel/set': () => ({ index: 1, name: '', keyConfigured: false, revision: 'r9' }) });
  await apply(r.request, s, d);
  const { name, secret, delete: remove, expectedName } = r.sent[0][1];
  assert.deepEqual(
    { name, secret, remove, expectedName },
    { name: '', secret: '', remove: true, expectedName: 'Team' },
  );
  const primary = (await read('channel.0')).fields.find((f) => f.path === 'delete')!;
  assert.match(primary.unavailable!, /primary channel cannot be deleted/);
});

test('repeating is switched off before the modem changes and on after it', async () => {
  const repeat = await read('repeat', {
    'meshcore/radio-options': { clientRepeat: true, pathHashMode: 0, repeatFrequencies: [] },
  });
  const order = (clientRepeat: boolean) => {
    const base = newDraft(baselineOf(repeat)),
      d = { ...base, edits: { clientRepeat } };
    return coreOrder(['vars', 'channel.10', 'power', 'modem', 'channel.2', 'repeat', 'name'], () => d);
  };
  assert.deepEqual(order(false), ['name', 'repeat', 'modem', 'power', 'channel.2', 'channel.10', 'vars']);
  assert.deepEqual(order(true), ['name', 'modem', 'power', 'repeat', 'channel.2', 'channel.10', 'vars']);
});

test('syncing the clock uses the current name and reports the radio’s time', async () => {
  const r = radio();
  assert.equal((await syncClock(r.request, companion)).radioSeconds, 1000);
  assert.deepEqual(r.sent, [
    ['meshcore/device/set', { identity: 'aa11', expectedName: 'Base', name: '', syncClock: true, confirm: true }],
  ]);
});

test('clock differences and frequency ranges read as plain text', () => {
  const off = (seconds: number) => clockDifference({ radioSeconds: 1e9 + seconds, hostSeconds: 1e9 });
  assert.deepEqual([3, -30, -300, 7200, -86400 * 400].map(off), [
    'matches this computer',
    '30 s behind this computer',
    '5 min behind this computer',
    '2 h ahead of this computer',
    '400 days behind this computer',
  ]);
  assert.equal(
    repeatRanges([
      { lowerKHz: 433000, upperKHz: 433000 },
      { lowerKHz: 869400, upperKHz: 869650 },
    ]),
    '433 MHz, 869.4–869.65 MHz',
  );
  assert.equal(repeatRanges(null), 'None reported');
});

test('every field a section reports has a labelled row, and every catalog entry has a field', async () => {
  const seen = new Set<string>(['clock.clock']); // an action with its own panel
  for (const panel of new Set(meshcoreCatalog.map((e) => e.panel))) {
    if (panel === 'clock') continue;
    const view = await read(panel === 'channel.*' ? 'channel.1' : panel),
      rows = sectionRows(view, meshcoreLayout.entries(view.section));
    assert.equal(rows.length, view.fields.length, panel);
    for (const { entry } of rows) {
      seen.add(entry.path);
      assert.ok(entry.label && entry.help, entry.path);
    }
  }
  assert.deepEqual(
    meshcoreCatalog.map((e) => e.path).filter((path) => !seen.has(path)),
    [],
  );
});

test('every choice has a plain label, except numbers that speak for themselves', async () => {
  for (const section of ['modem', 'policy', 'repeat'])
    for (const { entry, field } of sectionRows(await read(section), meshcoreLayout.entries(section)))
      for (const o of field.options ?? [])
        assert.ok(entry.optionLabels?.[o.name] || entry.path === 'modem.sf', `${entry.path} ${o.name}`);
});
