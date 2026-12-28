import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import type { MtPlan, MtRestorePreview, MtSectionInfo, RestorePreview } from '../../bridge/types.ts';
import { meshcoreRestore, meshtasticRestore, restoreQuestion } from './restore.ts';

const infos: MtSectionInfo[] = JSON.parse(
  readFileSync(new URL('../../config/catalog/meshtastic-sections.json', import.meta.url), 'utf8'),
);
const mtPreview = (sections: MtRestorePreview['sections']): MtRestorePreview => ({
  local: 1,
  model: 'HELTEC_V3',
  firmware: '2.7.0',
  secrets: false,
  revision: 'r1',
  sections,
  unsupported: null,
});
const plan = (more: Partial<MtPlan>): MtPlan => ({
  section: 'x',
  strategy: 'direct',
  reboot: false,
  reason: '',
  requiresConfirmReboot: false,
  autoReconnect: false,
  ...more,
});

test('Meshtastic differences use the words of the Configuration page', () => {
  const p = meshtasticRestore(
    mtPreview([
      {
        section: 'config.lora',
        changes: [
          { path: 'hop_limit', current: 2, desired: 3 },
          { path: 'tx_enabled', current: false, desired: true },
        ],
        plan: plan({ reboot: true, rebootFields: ['hop_limit'] }),
      },
      { section: 'channel.0', changes: null, secretChanges: ['settings.psk'], plan: plan({}) },
      { section: 'owner', changes: null, plan: plan({}) },
    ]),
    infos,
  );
  assert.equal(p.source, 'HELTEC_V3 2.7.0');
  assert.deepEqual(
    p.sections.map((s) => [s.id, s.title, s.secrets.length, s.restarts]),
    [
      ['config.lora', 'LoRa radio', 0, true],
      ['channel.0', 'Channel 0', 1, false],
    ],
    'a section without differences is not offered',
  );
  assert.deepEqual(p.sections[0].changes[0], { label: 'Hop limit', current: '2', next: '3' });
  assert.deepEqual([p.sections[0].changes[1].current, p.sections[0].changes[1].next], ['Off', 'On']);
  const question = restoreQuestion(p.sections[0], 'default');
  assert.equal(question.title, 'Restore LoRa radio?');
  assert.match(question.text, /The radio restarts because of Hop limit/);
  assert.deepEqual(question.facts, [
    ['Radio', 'default'],
    ['Hop limit', '2 → 3'],
    ['Transmit', 'Off → On'],
  ]);
  const secret = restoreQuestion(p.sections[1], 'default').facts ?? [];
  assert.deepEqual(
    secret.map(([, value]) => value),
    ['default', 'Replaced (not shown)'],
  );
});

test('Skipped Meshtastic settings say why, and unknown fields are only counted', () => {
  const { sections, skipped } = meshtasticRestore(
    mtPreview([
      {
        section: 'channel.1',
        changes: null,
        skipped: [
          { path: 'settings.psk', reason: 'secret not included in the backup' },
          { path: 'settings.id', reason: 'unsupported field differs; not restored' },
        ],
      },
    ]),
    infos,
  );
  assert.deepEqual(sections, []);
  assert.equal(skipped.length, 2);
  assert.match(skipped[0].label, /^Channel 1: /);
  assert.match(skipped[0].reason, /without keys and passwords/);
  assert.equal(skipped[1].reason, '1 value differs that MeshBridge does not write.');
  assert.ok(!JSON.stringify(skipped).includes('settings.'), 'no raw field path');
});

test('No Meshtastic section shows its raw id', () => {
  for (const { id } of infos) {
    const p = meshtasticRestore(
      mtPreview([
        { section: id, changes: [{ path: 'x', current: 1, desired: 2 }], skipped: [{ path: 'y', reason: 'z' }] },
      ]),
      infos,
    );
    assert.notEqual(p.sections[0].title, id);
    assert.ok(!p.sections[0].title.includes('.') && !p.skipped[0].label.includes('.'), id);
  }
});

const settings = {
  identity: 'aa',
  version: 14,
  firmware: 'v1.15',
  model: 'Heltec V3',
  name: 'Base',
  position: { latE6: 0, lonE6: 0 },
  policy: { multiAck: 0, location: 0, telemetry: 0, manualContacts: 0 },
  rf: { frequencyKHz: 910525, bandwidthHz: 62500, sf: 7, cr: 5, power: 20 },
  tuning: { rxDelayBaseMilli: 0, airtimeFactorMilli: 1000 },
  autoAdd: { flags: 0, maxHops: 0 },
  radioOptions: { clientRepeat: false, pathHashMode: 0 },
  customVars: [{ name: 'gps', value: '0' }],
  channels: [
    { index: 0, name: 'Public', keyConfigured: true },
    { index: 1, name: '', keyConfigured: false },
    { index: 2, name: 'Old', keyConfigured: true },
  ],
};
const corePreview = (
  sections: string[],
  change: Record<string, unknown>,
  more: Partial<RestorePreview> = {},
): RestorePreview => ({ current: settings, desired: { ...settings, ...change }, sections, revision: 'r2', ...more });

test('MeshCore differences use the words of the Configuration page', () => {
  const p = meshcoreRestore(
    corePreview(['name', 'rf-modem', 'rf-power', 'policy', 'tuning', 'auto-add', 'path-hash-mode', 'custom-var:gps'], {
      name: 'Hill',
      rf: { frequencyKHz: 915000, bandwidthHz: 250000, sf: 7, cr: 5, power: 14 },
      policy: { ...settings.policy, location: 1 },
      tuning: { rxDelayBaseMilli: 0, airtimeFactorMilli: 2000 },
      autoAdd: { flags: 4, maxHops: 0 },
      radioOptions: { clientRepeat: false, pathHashMode: 1 },
      customVars: [{ name: 'gps', value: '1' }],
    }),
  );
  assert.equal(p.source, 'Heltec V3 v1.15');
  assert.deepEqual(
    p.sections.map((s) => [s.id, s.title, s.changes.length]),
    [
      ['name', 'Name', 1],
      ['rf-modem', 'Modem', 2],
      ['rf-power', 'Transmit power', 1],
      ['policy', 'Sharing policy', 1],
      ['tuning', 'Tuning', 1],
      ['auto-add', 'Automatic contact add', 1],
      ['path-hash-mode', 'Path ID size', 1],
      ['custom-var:gps', 'Custom variables', 1],
    ],
  );
  assert.deepEqual(p.sections[0].changes[0], { label: 'Name', current: 'Base', next: 'Hill' });
  assert.deepEqual(
    p.sections[1].changes.map((c) => [c.label, c.current, c.next]),
    [
      ['Frequency', '910.525 MHz', '915 MHz'],
      ['Bandwidth', '62.5 kHz', '250 kHz'],
    ],
  );
  assert.match(p.sections[1].warnings[0], /allowed to use/);
  assert.deepEqual(p.sections[7].changes[0], { label: 'gps', current: '0', next: '1' });
});

test('MeshCore channels show a new key without its value, and an emptied slot as deleted', () => {
  const p = meshcoreRestore(
    corePreview(
      ['channel:1', 'channel:2'],
      {
        channels: [
          settings.channels[0],
          { index: 1, name: 'Team', keyConfigured: true },
          { index: 2, name: '', keyConfigured: false },
        ],
      },
      { channelKeyChanged: true, changedKeySlots: [1, 2] },
    ),
  );
  assert.deepEqual(
    p.sections.map((s) => [s.title, s.changes, s.secrets]),
    [
      ['Channel 1', [{ label: 'Name', current: 'Empty', next: 'Team' }], ['Key']],
      ['Channel 2', [{ label: 'Channel', current: 'Old', next: 'Deleted' }], []],
    ],
  );
  const single = meshcoreRestore({
    ...corePreview(['channel'], {}, { channelKeyChanged: true }),
    current: { ...settings, channels: undefined, channel: { index: 3, name: 'A', keyConfigured: true } },
    desired: { ...settings, channels: undefined, channel: { index: 3, name: 'A', keyConfigured: true } },
  });
  assert.deepEqual(
    [single.sections[0].title, single.sections[0].changes, single.sections[0].secrets],
    ['Channel 3', [], ['Key']],
  );
});

test('Repeating is switched off before the modem changes and on after it', () => {
  const order = (on: boolean) =>
    meshcoreRestore(
      corePreview(['name', 'rf-modem', 'rf-power', 'client-repeat'], {
        radioOptions: { clientRepeat: on, pathHashMode: 0 },
      }),
    ).sections.map((s) => s.id);
  assert.deepEqual(order(false), ['name', 'client-repeat', 'rf-modem', 'rf-power']);
  assert.deepEqual(order(true), ['name', 'rf-modem', 'client-repeat', 'rf-power']);
});
