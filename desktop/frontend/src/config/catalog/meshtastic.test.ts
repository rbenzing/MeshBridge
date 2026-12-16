import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import { meshtasticCatalog } from './meshtastic.ts';
import { catalogPath, catalogSection, meshtasticTabs, type FieldEntry } from './types.ts';

type Meta = {
  path: string;
  type: string;
  access: 'editable' | 'read-only' | 'unsupported';
  max?: number;
  options?: { name: string }[];
};
type Section = { id: string; access: string; fields: Meta[] | null };

const sections: Section[] = JSON.parse(fs.readFileSync(new URL('./meshtastic-sections.json', import.meta.url), 'utf8'));
const fixture = new Map<string, Meta>(); // catalog path -> metadata (channel slots share one key)
const fixtureIndex = new Map<string, number>(); // catalog path -> position within its section
for (const s of sections)
  (s.fields ?? []).forEach((f, i) => {
    fixture.set(catalogPath(s.id, f.path), f);
    fixtureIndex.set(catalogPath(s.id, f.path), i);
  });
const sectionKeys = [...new Set(sections.map((s) => catalogSection(s.id)))];
/** The catalog section of a catalog path: the longest section key that prefixes it. */
const sectionOf = (path: string) =>
  sectionKeys.filter((k) => path.startsWith(k + '.')).sort((a, b) => b.length - a.length)[0];
const byPath = new Map(meshtasticCatalog.map((e) => [e.path, e]));

/** Section-to-tab mapping, docs/ux/05-modes-onboarding-config.md §1.6 and 03-information-architecture.md §4.6. */
const expectedTab = (section: string) => {
  if (['owner', 'config.device', 'config.display', 'config.power'].includes(section)) return 'general';
  if (section === 'config.lora') return 'radio';
  if (section === 'channel.*') return 'channels';
  if (section === 'config.position') return 'position';
  if (['config.bluetooth', 'config.network', 'module.mqtt'].includes(section)) return 'connectivity';
  if (['config.security', 'config.sessionkey'].includes(section)) return 'security';
  if (section.startsWith('module.')) return 'modules';
  return undefined;
};

/** The §1.6 Standard fields, in the listed order per panel. region and tx_power are editable in the fixture. */
const standard = [
  'owner.long_name',
  'owner.short_name',
  'owner.id',
  'owner.hw_model',
  'config.device.role',
  'config.device.tzdef',
  'config.display.screen_on_secs',
  'config.display.units',
  'config.display.use_12h_clock',
  'config.display.flip_screen',
  'config.lora.region',
  'config.lora.modem_preset',
  'config.lora.hop_limit',
  'config.lora.tx_enabled',
  'config.lora.tx_power',
  'channel.*.settings.name',
  'channel.*.role',
  'channel.*.settings.psk',
  'channel.*.settings.module_settings.position_precision',
  'channel.*.settings.module_settings.is_muted',
  'config.position.gps_mode',
  'config.position.position_broadcast_secs',
  'config.position.position_broadcast_smart_enabled',
  'config.bluetooth.mode',
  'config.bluetooth.fixed_pin',
  'config.network.wifi_enabled',
  'config.network.wifi_ssid',
  'config.network.wifi_psk',
  'module.mqtt.enabled',
  'module.mqtt.address',
  'module.mqtt.username',
  'module.mqtt.password',
  'module.mqtt.encryption_enabled',
  'module.mqtt.tls_enabled',
  'module.mqtt.map_reporting_enabled',
  'config.security.public_key',
];

test('every editable fixture field has exactly one catalog entry', () => {
  const editable = [...fixture].filter(([, f]) => f.access === 'editable').map(([p]) => p);
  const missing = editable.filter((p) => !byPath.has(p));
  assert.deepEqual(missing, [], `editable fields without a catalog entry: ${missing.join(', ')}`);
  for (const p of editable)
    assert.equal(meshtasticCatalog.filter((e) => e.path === p).length, 1, `${p} has more than one entry`);
});

test('the read-only identity values are catalogued', () => {
  for (const p of ['owner.id', 'owner.hw_model', 'config.security.public_key']) {
    assert.ok(fixture.has(p), `${p} missing from the fixture`);
    assert.ok(byPath.has(p), `${p} missing from the catalog`);
  }
});

test('entries name fixture fields, catalog dependencies and fixture options; placement follows the mapping', () => {
  const problems: string[] = [];
  for (const e of meshtasticCatalog) {
    const meta = fixture.get(e.path);
    if (!meta) {
      problems.push(`${e.path}: not a fixture field`);
      continue;
    }
    const section = sectionOf(e.path);
    if (e.panel !== section) problems.push(`${e.path}: panel ${e.panel}, expected ${section}`);
    if (!(meshtasticTabs as readonly string[]).includes(e.tab)) problems.push(`${e.path}: unknown tab ${e.tab}`);
    if (e.tab !== expectedTab(section)) problems.push(`${e.path}: tab ${e.tab}, expected ${expectedTab(section)}`);
    for (const d of e.dependsOn ?? [])
      if (!byPath.has(d.path)) problems.push(`${e.path}: depends on unknown ${d.path}`);
    const names = new Set((meta.options ?? []).map((o) => o.name));
    for (const k of Object.keys(e.optionLabels ?? {}))
      if (!names.has(k)) problems.push(`${e.path}: option label for unknown option ${k}`);
    if (meta.access === 'editable')
      for (const n of names) if (!e.optionLabels?.[n]) problems.push(`${e.path}: no label for option ${n}`);
    if (e.editor === 'bitflags') {
      const bits = (e.flags ?? []).map((f) => f.bit);
      if (!bits.length || bits.some((b) => b <= 0 || (b & (b - 1)) !== 0))
        problems.push(`${e.path}: flag bits must be powers of two`);
      if (bits.reduce((a, b) => a | b, 0) !== meta.max)
        problems.push(`${e.path}: flags do not cover the field maximum ${meta.max}`);
    }
  }
  assert.deepEqual(problems, []);
});

test('dependencies match §1.6', () => {
  const deps = (e: FieldEntry) => (e.dependsOn ?? []).map((d) => d.path);
  const smart = 'config.position.position_broadcast_smart_enabled';
  assert.deepEqual(deps(byPath.get('config.position.broadcast_smart_minimum_distance')!), [smart]);
  assert.deepEqual(deps(byPath.get('config.position.broadcast_smart_minimum_interval_secs')!), [smart]);
  const smartWhen = byPath.get('config.position.broadcast_smart_minimum_distance')!.dependsOn![0].when;
  assert.equal(smartWhen(true), true);
  assert.equal(smartWhen(false), false);

  const pin = byPath.get('config.bluetooth.fixed_pin')!.dependsOn!;
  assert.deepEqual(
    pin.map((d) => d.path),
    ['config.bluetooth.mode'],
  );
  assert.equal(pin[0].when('FIXED_PIN'), true);
  assert.equal(pin[0].when('RANDOM_PIN'), false);
  assert.equal(pin[0].when('NO_PIN'), false);

  for (const f of ['wifi_ssid', 'wifi_psk'])
    assert.deepEqual(deps(byPath.get(`config.network.${f}`)!), ['config.network.wifi_enabled']);

  // Each module field other than `enabled` depends on that module's catalogued `enabled`; nothing else has dependencies.
  const gated = new Set([
    'config.position.broadcast_smart_minimum_distance',
    'config.position.broadcast_smart_minimum_interval_secs',
    'config.bluetooth.fixed_pin',
    'config.network.wifi_ssid',
    'config.network.wifi_psk',
  ]);
  for (const e of meshtasticCatalog) {
    const section = sectionOf(e.path);
    const enabled = `${section}.enabled`;
    if (section.startsWith('module.') && byPath.has(enabled) && e.path !== enabled) {
      assert.deepEqual(deps(e), [enabled], `${e.path} should depend on ${enabled}`);
      assert.equal(e.dependsOn![0].when(true), true);
      assert.equal(e.dependsOn![0].when(false), false);
    } else if (!gated.has(e.path)) assert.deepEqual(deps(e), [], `${e.path} should have no dependency`);
  }
});

test('paths unique, labels unique per panel, help is plain text', () => {
  const paths = meshtasticCatalog.map((e) => e.path);
  assert.deepEqual(
    paths.filter((p, i) => paths.indexOf(p) !== i),
    [],
    'duplicate paths',
  );
  const labels = meshtasticCatalog.map((e) => `${e.panel} › ${e.label}`);
  assert.deepEqual(
    labels.filter((l, i) => labels.indexOf(l) !== i),
    [],
    'duplicate labels within a panel',
  );
  const snake = /\b[a-z0-9]+(?:_[a-z0-9]+)+\b/;
  const problems: string[] = [];
  for (const e of meshtasticCatalog) {
    if (!e.label.trim()) problems.push(`${e.path}: empty label`);
    if (e.label[0] !== e.label[0].toUpperCase()) problems.push(`${e.path}: label not sentence case`);
    if (!e.help.trim() || !e.help.endsWith('.'))
      problems.push(`${e.path}: help must be non-empty and end with a full stop`);
    for (const [k, t] of [
      ['help', e.help],
      ['more', e.more ?? ''],
    ] as const) {
      if (snake.test(t)) problems.push(`${e.path}: ${k} contains a raw field name (${t.match(snake)![0]})`);
      if (/TODO/i.test(t)) problems.push(`${e.path}: ${k} contains TODO`);
    }
    if (e.more !== undefined && !e.more.endsWith('.')) problems.push(`${e.path}: more must end with a full stop`);
  }
  assert.deepEqual(problems, []);
});

test('the Standard entries are exactly the §1.6 Standard fields', () => {
  const actual = meshtasticCatalog.filter((e) => e.level === 'standard').map((e) => e.path);
  assert.deepEqual([...actual].sort(), [...standard].sort());
});

test('panels list Standard fields first in §1.6 order, then the rest in fixture order', () => {
  for (const panel of new Set(meshtasticCatalog.map((e) => e.panel))) {
    const entries = meshtasticCatalog.filter((e) => e.panel === panel).sort((a, b) => a.order - b.order);
    const orders = entries.map((e) => e.order);
    assert.equal(new Set(orders).size, orders.length, `${panel}: duplicate order values`);
    const firstAdvanced = entries.findIndex((e) => e.level === 'advanced');
    const std = entries.filter((e) => e.level === 'standard').map((e) => e.path);
    if (firstAdvanced >= 0)
      assert.ok(
        entries.slice(firstAdvanced).every((e) => e.level === 'advanced'),
        `${panel}: Standard after Advanced`,
      );
    assert.deepEqual(
      std,
      standard.filter((p) => sectionOf(p) === panel),
      `${panel}: Standard order`,
    );
    const adv = entries.filter((e) => e.level === 'advanced').map((e) => fixtureIndex.get(e.path)!);
    assert.deepEqual(
      adv,
      [...adv].sort((a, b) => a - b),
      `${panel}: Advanced fields out of fixture order`,
    );
  }
});

test('special editors: channel key and bit fields', () => {
  assert.equal(byPath.get('channel.*.settings.psk')!.editor, 'base64-key');
  assert.equal(byPath.get('config.position.position_flags')!.editor, 'bitflags');
  assert.equal(byPath.get('config.network.enabled_protocols')!.editor, 'bitflags');
  assert.deepEqual(
    meshtasticCatalog
      .filter((e) => e.editor)
      .map((e) => e.path)
      .sort(),
    ['channel.*.settings.psk', 'config.network.enabled_protocols', 'config.position.position_flags'],
  );
});

test('every entry has its raw field name as a search alias', () => {
  for (const e of meshtasticCatalog)
    assert.ok(e.aliases?.includes(e.path.split('.').pop()!), `${e.path}: raw field name alias missing`);
});
