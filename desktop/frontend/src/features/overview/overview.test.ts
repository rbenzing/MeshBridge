import { test } from 'node:test';
import assert from 'node:assert/strict';
import type { ConversationSummary, Core, DeviceSettings, RecordItem, State } from '../../bridge/types.ts';
import type { SettingField, SettingsSection } from '../../config/section.ts';
import { meshcoreLayout, meshtasticLayout } from '../../config/catalog/layout.ts';
import type { ObservedNode } from '../../observe/contract.ts';
import { attention, batteryLevel, heard, summaryRows, type AttentionInput, type Readout } from './overview.ts';

const field = (path: string, value: unknown, more: Partial<SettingField> = {}): SettingField => ({
  path,
  type: 'enum',
  access: 'editable',
  value,
  ...more,
});
const lora = (values: Record<string, unknown> = {}): Readout => {
  const v = { region: 'EU_868', use_preset: true, modem_preset: 'LONG_FAST', hop_limit: 3, ...values };
  const section: SettingsSection = {
    local: 1,
    revision: 'r',
    section: 'config.lora',
    fields: Object.entries(v).map(([path, value]) =>
      field(path, value, typeof value === 'string' ? { options: [] } : {}),
    ),
  };
  return { protocol: 'meshtastic', lora: section };
};
const device: DeviceSettings = {
  self: {
    key: 'ab'.repeat(32),
    name: 'Base',
    frequency: 869.525,
    sf: 8,
    maxPower: 22,
    policy: { multiAck: 0, location: 0, telemetry: 0, manualContacts: 0 },
  },
  clock: 0,
  position: { latE6: 0, lonE6: 0 },
  rf: { frequencyKHz: 869525, bandwidthHz: 62500, sf: 8, cr: 5, power: 20 },
};
const core = (radioSeconds: number, change: Partial<DeviceSettings['self']['policy']> = {}): Readout => ({
  protocol: 'meshcore',
  device: { ...device, self: { ...device.self, policy: { ...device.self.policy, ...change } } },
  clock: { radioSeconds, hostSeconds: 100000 },
});
const conversation = (id: string, queued: number): ConversationSummary => ({
  conversation: id,
  unread: 0,
  queued,
  last: {} as RecordItem,
});
const calm: AttentionInput = {
  protocol: 'meshtastic',
  readout: lora(),
  notices: {},
  conversations: [conversation('channel:0', 0)],
  newContacts: 0,
  mapProblems: [],
};
const ids = (change: Partial<AttentionInput>) => attention({ ...calm, ...change }).map((a) => a.id);

test('a radio without anything to look at has an empty list', () => {
  assert.deepEqual(attention(calm), []);
  assert.deepEqual(ids({ protocol: 'meshcore', readout: core(100000) }), []);
  assert.deepEqual(ids({ readout: undefined }), [], 'nothing is claimed about settings that were not read');
});

test('warnings come before what merely waits, the region first', () => {
  assert.deepEqual(
    ids({
      conversations: [conversation('channel:0', 2)],
      newContacts: 1,
      notificationError: 'x',
      mapProblems: ['offline.pmtiles: bad header'],
      notices: { 'mt:config.lora': { state: 'unverified', message: '' } },
      readout: lora({ region: 'UNSET' }),
    }),
    ['region', 'unverified mt:config.lora', 'maps', 'notifications', 'contacts', 'outbox'],
  );
});

test('the clock is mentioned past a minute, in either direction', () => {
  const clock = (seconds: number) => ids({ protocol: 'meshcore', readout: core(seconds) });
  assert.deepEqual(clock(100060), []);
  assert.deepEqual(clock(100061), ['clock']);
  assert.deepEqual(clock(99939), ['clock']);
  const [item] = attention({ ...calm, protocol: 'meshcore', readout: core(0) });
  assert.match(item.text!, /^It is 28 h behind this computer\./);
});

test('only unverified writes of the firmware in use are listed, and a channel leads to the list of channels', () => {
  const notices = {
    'mt:channel.3': { state: 'unverified', message: '' },
    'mt:config.position': { state: 'failed', message: 'refused' },
    'mc:name': { state: 'unverified', message: '' },
  } as const;
  const [item, ...more] = attention({ ...calm, notices });
  assert.equal(more.length, 0);
  assert.equal(item.title, 'Channel 3: written, unverified');
  assert.deepEqual(item.action?.to, {
    page: 'configuration',
    path: meshtasticLayout.entries('channel.*')[0].path,
    tabOnly: true,
  });
});

test('the outbox counts messages and opens the first conversation that has one', () => {
  const [one] = attention({ ...calm, conversations: [conversation('channel:0', 0), conversation('node:a', 1)] });
  assert.equal(one.title, '1 message waits in the outbox');
  assert.deepEqual(one.action?.to, { page: 'messages', write: { conversation: 'node:a' } });
  const [many] = attention({ ...calm, conversations: [conversation('channel:0', 2), conversation('node:a', 1)] });
  assert.equal(many.title, '3 messages wait in the outbox');
});

test('original error texts are kept as details, never as the title', () => {
  const error = 'dial tcp: i/o timeout';
  for (const a of attention({ ...calm, core: { error } as Core, mapProblems: [error], notificationError: error })) {
    assert.equal(a.detail, error);
    assert.doesNotMatch(a.title + a.text, /dial/);
  }
});

const shown = (r: Readout, name?: string, channels: string[] | undefined = ['Public', 'Team']) =>
  Object.fromEntries(summaryRows(r, name, channels).map((x) => [x.label, x.value]));

test('settings read like on the Configuration page', () => {
  assert.deepEqual(shown(lora(), 'Base camp'), {
    Name: 'Base camp',
    Region: 'European Union 868 MHz',
    'Modem preset': 'Long Fast',
    'Hop limit': '3',
    Channels: 'Public, Team',
  });
  assert.deepEqual(shown(core(0)), {
    Name: 'Base',
    'Radio channel': '869.525 MHz, 62.5 kHz wide, spreading factor 8',
    'Transmit power': '20 dBm',
    Location: 'Not shared',
    Channels: 'Public, Team',
  });
  assert.equal(shown(core(0, { location: 1 })).Location, 'Shared when it announces itself');
  assert.equal(shown(lora(), undefined, []).Channels, 'None');
  assert.equal(shown(lora()).Name, 'Not set');
  const unread = summaryRows(core(0), '', undefined).find((r) => r.label === 'Channels');
  assert.equal(unread?.value, 'Not read yet', 'channels nobody read are not reported as missing');
});

test('a preset that is switched off is not shown as if it were in use', () => {
  const preset = summaryRows(lora({ use_preset: false }), '', []).find((r) => r.label === 'Modem preset');
  assert.equal(preset?.value, 'Off, own values');
  assert.deepEqual(preset?.to, { page: 'configuration', path: 'config.lora.use_preset' });
});

test('every setting it links to exists on the Configuration page', () => {
  for (const [layout, readout] of [
    [meshtasticLayout, lora()],
    [meshcoreLayout, core(0)],
  ] as const)
    for (const { label, to } of [
      ...summaryRows(readout, '', []),
      ...attention({
        ...calm,
        protocol: readout.protocol,
        readout: readout.protocol === 'meshcore' ? core(0) : lora({ region: 'UNSET' }),
      }).map((a) => ({ label: a.id, to: a.action!.to })),
    ]) {
      assert.equal(to.page, 'configuration');
      const path = to.page === 'configuration' ? to.path : undefined;
      assert.ok(
        layout.catalog.some((e) => e.path === path),
        `${label}: ${path}`,
      );
    }
});

test('battery: percent, external power, volts, and nothing before the radio reported it', () => {
  const mesh = (battery?: number) => batteryLevel({ local: 7, nodes: [{ id: 7, metrics: { battery } }] } as State);
  assert.equal(mesh(87), '87 %');
  assert.equal(mesh(101), 'External power');
  assert.equal(mesh(), undefined);
  assert.equal(batteryLevel({ meshcore: { batteryMV: 4021 } } as State), '4.02 V');
  assert.equal(batteryLevel({ meshcore: { batteryMV: 0 } } as State), undefined);
});

test('the radio does not count itself as heard', () => {
  const node = (n: string, more: Partial<ObservedNode> = {}): ObservedNode => ({
    node: n,
    firmware: 'meshtastic',
    lastHeard: '2026-01-01T00:00:00Z',
    ...more,
  });
  const nodes = [node('!a'), node('!b'), node('!c', { stale: true }), node('!d', { lastHeard: undefined })];
  assert.deepEqual(heard(nodes, '!a'), { total: 3, recent: 1 });
  assert.deepEqual(heard([], undefined), { total: 0, recent: 0 });
});
