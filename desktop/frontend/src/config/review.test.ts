// Review content for Meshtastic write units (docs/ux/05-modes-onboarding-config.md §3.5): labelled rows, secrets
// hidden, invalid rows, conflicts and the impact callouts taken from the server plan.
import test from 'node:test';
import assert from 'node:assert/strict';
import { coreReviewUnit, mtReviewUnit, type Describe } from './review.ts';
import { meshcoreLayout } from './catalog/layout.ts';
import { describeField } from './catalog/present.ts';
import type { SettingField, SettingsSection } from './section.ts';
import { baselineOf } from './section.ts';
import { newDraft, withEdit, withSecret, rebase } from '../state/drafts.ts';
import type { MtSection, MtPlan } from '../bridge/types.ts';

const describe: Describe = (path) => ({
  label:
    {
      modem_preset: 'Modem preset',
      hop_limit: 'Hop limit',
      'settings.name': 'Name',
      'settings.psk': 'Key',
      position_broadcast_secs: 'Share position every',
    }[path] ?? path,
  format: (v) => (v === true ? 'On' : v === false ? 'Off' : v === null ? 'Not set' : String(v)),
});
const section = (id: string, fields: MtSection['fields']): MtSection => ({
  local: 1,
  revision: 'r',
  section: id,
  unknownFields: false,
  fields,
});
const lora = section('config.lora', [
  {
    path: 'modem_preset',
    type: 'enum',
    access: 'editable',
    options: [
      { name: 'LONG_FAST', number: 0, allowed: true },
      { name: 'SHORT_FAST', number: 6, allowed: true },
    ],
    value: 'LONG_FAST',
  },
  { path: 'hop_limit', type: 'uint32', access: 'editable', min: 1, max: 7, value: 3 },
]);
const plan = (p: Partial<MtPlan>): MtPlan => ({
  section: 'config.lora',
  strategy: 'direct',
  reboot: false,
  reason: 'applies without a restart',
  requiresConfirmReboot: false,
  autoReconnect: false,
  ...p,
});

test('rows use catalog labels and formatted values; a hop limit change alone has no impact', () => {
  const d = withEdit(newDraft(baselineOf(lora)), 'hop_limit', 5);
  const u = mtReviewUnit({ unit: 'mt:config.lora', title: 'LoRa', section: lora, draft: d, plan: plan({}), describe });
  assert.deepEqual(u.changes, [{ setting: 'Hop limit', current: '3', next: '5' }]);
  assert.equal(u.restarts, false);
  assert.deepEqual(u.impacts, []);
  assert.equal(u.invalid, undefined);
  assert.equal(u.id, 'mt:config.lora');
  assert.equal(u.title, 'LoRa');
});

test('a restarting plan requires the acknowledgement and explains why; a modem change warns about the network', () => {
  const d = withEdit(newDraft(baselineOf(lora)), 'modem_preset', 'SHORT_FAST');
  const u = mtReviewUnit({
    unit: 'mt:config.lora',
    title: 'LoRa',
    section: lora,
    draft: d,
    plan: plan({
      reboot: true,
      strategy: 'transaction',
      reason: 'LoRa settings apply after a restart',
      rebootFields: ['modem_preset'],
      bluetoothDropOnSet: true,
    }),
    describe,
  });
  assert.equal(u.restarts, true);
  assert.deepEqual(
    u.impacts?.map((i) => [i.variant, i.title]),
    [
      ['warning', 'The radio will restart'],
      ['warning', 'Bluetooth disconnects'],
      ['warning', 'This radio joins a different network'],
    ],
  );
  assert.equal(
    u.impacts![0].body,
    'Changing Modem preset restarts the radio. The change is verified after it reconnects.',
  );
  assert.equal(
    JSON.stringify(u).includes('LoRa settings apply after a restart'),
    false,
    'the server reason (raw field names) is not shown',
  );
  const always = mtReviewUnit({
    unit: 'mt:config.lora',
    title: 'LoRa',
    section: lora,
    draft: d,
    plan: plan({ reboot: true, reason: 'firmware reboots after every set of this section' }),
    describe,
  });
  assert.equal(
    always.impacts![0].body,
    'Writing these settings restarts the radio. The change is verified after it reconnects.',
  );
  assert.match(u.impacts![2].body!, /no longer hear/);
  assert.match(u.impacts![2].body!, /will not be sent/);
});

test('secrets are never shown: current is Set or Not set, and the new value is hidden', () => {
  const ch = section('channel.1', [
    { path: 'settings.name', type: 'string', access: 'editable', value: 'a' },
    { path: 'settings.psk', type: 'bytes', access: 'editable', secret: true, redacted: true, set: false, value: null },
  ]);
  const u = mtReviewUnit({
    unit: 'mt:channel.1',
    title: 'Channel 1',
    section: ch,
    draft: withSecret(newDraft(baselineOf(ch)), 'settings.psk', 'AQ=='),
    plan: plan({ section: 'channel.1' }),
    describe,
  });
  assert.deepEqual(u.changes, [{ setting: 'Key', current: 'Not set', next: '', secret: true }]);
  assert.equal(JSON.stringify(u).includes('AQ=='), false, 'the secret is nowhere in the review');
  assert.deepEqual(
    u.impacts?.map((i) => i.title),
    ['Other nodes need the same channel name and key'],
    'a channel key change is a network change',
  );
});

test('invalid values are listed with their labels and Apply stays blocked by the dialog', () => {
  const d = withEdit(newDraft(baselineOf(lora)), 'hop_limit', 9);
  const u = mtReviewUnit({ unit: 'mt:config.lora', title: 'LoRa', section: lora, draft: d, describe });
  assert.deepEqual(u.invalid, [{ setting: 'Hop limit', message: 'must be 1–7' }]);
  assert.equal(u.restarts, false, 'without a plan (not requested while invalid) nothing is claimed');
});

test('conflicts name the setting and the value now on the radio', () => {
  let d = withEdit(newDraft(baselineOf(lora)), 'hop_limit', 5);
  d = rebase(d, { ...d.baseline, values: { ...d.baseline.values, hop_limit: 4 }, revision: 'r2' });
  const u = mtReviewUnit({ unit: 'mt:config.lora', title: 'LoRa', section: lora, draft: d, plan: plan({}), describe });
  assert.deepEqual(u.conflicts, [{ setting: 'Hop limit', radio: '4' }]);
  assert.deepEqual(
    u.changes,
    [{ setting: 'Hop limit', current: '4', next: '5' }],
    'current is the value on the radio now',
  );
});

test('location sharing changes are called out', () => {
  const pos = section('config.position', [
    { path: 'position_broadcast_secs', type: 'uint32', access: 'editable', value: 900 },
  ]);
  const u = mtReviewUnit({
    unit: 'mt:config.position',
    title: 'Position',
    section: pos,
    draft: withEdit(newDraft(baselineOf(pos)), 'position_broadcast_secs', 60),
    plan: plan({ section: 'config.position' }),
    describe,
  });
  assert.deepEqual(
    u.impacts?.map((i) => [i.variant, i.title]),
    [['info', 'Location sharing changes']],
  );
});

// --- MeshCore: no server plan, so the impacts follow from what is being changed ---

const core = (id: string, fields: Partial<SettingField>[]): SettingsSection => ({
  local: 'aa11',
  revision: '',
  section: id,
  fields: fields.map((f) => ({ path: '', type: 'bool', access: 'editable', value: false, ...f })),
});
const coreReview = (view: SettingsSection, edits: Record<string, unknown>, secrets: Record<string, string> = {}) => {
  let d = newDraft(baselineOf(view));
  for (const [path, v] of Object.entries(edits)) d = withEdit(d, path, v);
  for (const [path, v] of Object.entries(secrets)) d = withSecret(d, path, v);
  return coreReviewUnit({
    unit: `mc:${view.section}`,
    title: 'T',
    section: view,
    draft: d,
    describe: describeField(meshcoreLayout, view.section, view.fields),
  });
};
const titles = (u: ReturnType<typeof coreReview>) => u.impacts!.map((i) => i.title);

test('MeshCore RF changes need the authorisation, in plain values', () => {
  const modem = core('modem', [
    { path: 'frequency', type: 'double', value: 910.525, step: 0.001 },
    {
      path: 'bandwidth',
      type: 'enum',
      value: '62500',
      options: [62500, 125000].map((n) => ({ name: String(n), number: n, allowed: true })),
    },
  ]);
  const u = coreReview(modem, { frequency: 915, bandwidth: '125000' });
  assert.deepEqual(u.changes, [
    { setting: 'Frequency', current: '910.525 MHz', next: '915 MHz' },
    { setting: 'Bandwidth', current: '62.5 kHz', next: '125 kHz' },
  ]);
  assert.equal(u.rfAuthorisation, true);
  assert.deepEqual(titles(u), ['This radio joins a different network']);
  assert.equal(
    coreReview(core('power', [{ path: 'power', type: 'int32', value: 20 }]), { power: 10 }).rfAuthorisation,
    true,
  );
  assert.equal(
    coreReview(core('name', [{ path: 'name', type: 'string', value: 'a' }]), { name: 'b' }).rfAuthorisation,
    undefined,
  );
});

test('MeshCore sharing more is a warning, sharing less is not', () => {
  const policy = core('policy', [
    { path: 'location' },
    {
      path: 'telemetryBase',
      type: 'enum',
      value: '1',
      options: [0, 1, 2].map((n) => ({ name: String(n), number: n, allowed: true })),
    },
  ]);
  assert.deepEqual(titles(coreReview(policy, { location: true })), ['This radio shares more with others']);
  assert.deepEqual(titles(coreReview(policy, { telemetryBase: '2' })), ['This radio shares more with others']);
  assert.deepEqual(titles(coreReview(policy, { telemetryBase: '0' })), []);
  const repeat = core('repeat', [{ path: 'clientRepeat' }]);
  assert.deepEqual(titles(coreReview(repeat, { clientRepeat: true })), ['This radio will send more often']);
});

test('MeshCore channels: the key is never shown, and deleting lists only the deletion', () => {
  const key = '00112233445566778899aabbccddeeff';
  const channel = core('channel.1', [
    { path: 'name', type: 'string', value: 'Team', minBytes: 1, maxBytes: 32 },
    { path: 'secret', type: 'hex', value: null, secret: true, set: true, lengths: [16] },
    { path: 'delete' },
  ]);
  const renamed = coreReview(channel, { name: 'Crew' }, { secret: key });
  assert.ok(!JSON.stringify(renamed).includes(key));
  assert.equal(renamed.invalid, undefined);
  assert.deepEqual(titles(renamed), ['Other radios need the same key']);
  assert.deepEqual(
    coreReview(channel, { name: 'Crew' }).invalid!.map((i) => i.setting),
    ['Key'],
  );
  const deleted = coreReview(channel, { name: 'Half typed', delete: true });
  assert.deepEqual(deleted.changes, [{ setting: 'Channel', current: 'Team', next: 'Deleted' }]);
  assert.equal(deleted.impacts![0].variant, 'critical');
  assert.equal(deleted.invalid, undefined);
});
