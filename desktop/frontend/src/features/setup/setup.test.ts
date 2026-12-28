import { test } from 'node:test';
import assert from 'node:assert/strict';
import type { Profile, Radio, Spec } from '../../bridge/types.ts';
import { catalogEntry } from '../../config/catalog/present.ts';
import { meshcoreLayout, meshtasticLayout } from '../../config/catalog/layout.ts';
import type { SettingsSection } from '../../config/section.ts';
import { kinds } from '../radios/connection.ts';
import { connectionChoices, outcome, setupSettings, startKind, stepsAt, syncSeconds, syncState } from './setup.ts';

const spec: Spec = { kind: 'serial', address: 'COM5', baud: 115200, protocol: 'meshtastic' };
const radio = (change: Partial<Radio> = {}): Radio => ({
  id: 'default',
  spec,
  connected: false,
  ready: false,
  auto: false,
  retrying: false,
  ...change,
});
const profile: Profile = { name: 'base', spec, auto: true };

test('the setup opens by itself only for someone who has neither a radio nor a decision', () => {
  const never = [radio({ spec: { kind: '', address: '', baud: 0, protocol: 'raw' } })];
  assert.equal(startKind({ version: 1 }, never, []), 'first');
  assert.equal(startKind({ version: 1 }, never, [profile]), 'existing-data');
  assert.equal(startKind({ version: 1 }, [radio({ connected: true })], []), 'existing-data');
  assert.equal(startKind({ version: 1 }, [radio({ retrying: true })], []), 'existing-data');
  for (const state of ['completed', 'dismissed'] as const)
    assert.equal(
      startKind({ version: 1, onboarding: { state, reason: '', at: '2026-12-11T10:00:00Z' } }, never, []),
      'returning',
    );
});

test('steps before the current one are done', () => {
  assert.deepEqual(
    stepsAt('settings').map((s) => s.state),
    ['done', 'done', 'current', 'upcoming'],
  );
});

test('every kind of connection can be chosen', () => {
  assert.deepEqual(
    connectionChoices.map((c) => c.kind),
    kinds.map((k) => k.value),
  );
});

test('a radio that takes long is not blamed while it sleeps', () => {
  const connected = radio({ connected: true });
  assert.equal(syncState(radio({ connected: true, ready: true }), 0), 'ready');
  assert.equal(syncState(connected, syncSeconds), 'waiting');
  assert.equal(syncState(connected, syncSeconds + 1), 'late');
  assert.equal(syncState({ ...connected, asleep: true }, syncSeconds + 1), 'waiting');
  assert.equal(syncState(radio({ retrying: true }), 1), 'waiting');
  assert.equal(syncState(radio(), 1), 'lost');
  assert.equal(syncState(undefined, 1), 'lost');
});

test('the settings offered exist in the catalogs', () => {
  for (const [layout, list] of [
    [meshtasticLayout, setupSettings.meshtastic],
    [meshcoreLayout, setupSettings.meshcore],
  ] as const)
    for (const { section, paths } of list)
      for (const path of paths) assert.ok(catalogEntry(layout, section, path.slice(section.length + 1)), path);
});

const section = (name: string, values: Record<string, string>): SettingsSection => ({
  local: 1,
  revision: 'r',
  section: name,
  fields: Object.entries(values).map(([path, value]) => ({
    path,
    value,
    type: 'string',
    access: 'editable',
    ...(path === 'region' ? { options: [] } : {}),
  })),
});

test('the last step reports what was read, and says when a write was not verified', () => {
  const read: Record<string, SettingsSection> = {
    'config.lora': section('config.lora', { region: 'EU_868', hop_limit: '3' }),
    owner: section('owner', { long_name: 'Base', short_name: 'BA' }),
  };
  const { facts, noRegion } = outcome(
    radio({ connected: true }),
    true,
    (s) => read[s],
    (s) => s === 'owner',
  );
  assert.equal(noRegion, false);
  assert.deepEqual(
    facts.map((f) => [f.label, f.value]),
    [
      ['Radio', 'default'],
      ['Connection', 'USB COM5'],
      ['Saved for next time', 'Yes'],
      ['Region', 'European Union 868 MHz'],
      ['Long name', 'Base (not verified)'],
      ['Short name', 'BA (not verified)'],
    ],
  );
});

test('a radio without a region is pointed out; settings that were not read are left out', () => {
  const result = outcome(
    radio(),
    false,
    (s) => (s === 'config.lora' ? section(s, { region: 'UNSET' }) : undefined),
    () => false,
  );
  assert.equal(result.noRegion, true);
  assert.equal(result.facts.length, 4);
  const raw = outcome(
    radio({ spec: { ...spec, protocol: 'raw' } }),
    false,
    () => assert.fail('a raw console has no settings'),
    () => false,
  );
  assert.equal(raw.facts.length, 3);
});
