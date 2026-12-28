// Meshtastic section write unit (docs/ux/05-modes-onboarding-config.md §3.1): the request bodies are built from the
// baseline read, never from user input, and secrets are sent only when edited in this draft.
import test from 'node:test';
import assert from 'node:assert/strict';
import { sectionRoute, planBody, renewed, setBody } from './meshtastic.ts';
import { baselineOf, clientErrors, type SettingsSection } from '../section.ts';
import { newDraft, withEdit, withSecret } from '../../state/drafts.ts';
import { isStale } from '../../bridge/errors.ts';
import type { MtSection, MtPlan } from '../../bridge/types.ts';

const read: MtSection = {
  local: 7,
  revision: 'rev-1',
  section: 'channel.1',
  unknownFields: false,
  fields: [
    { path: 'settings.name', type: 'string', access: 'editable', maxBytes: 11, value: 'old' },
    {
      path: 'role',
      type: 'enum',
      access: 'editable',
      options: [
        { name: 'DISABLED', number: 0, allowed: true },
        { name: 'SECONDARY', number: 2, allowed: true },
      ],
      value: 'DISABLED',
    },
    {
      path: 'settings.psk',
      type: 'bytes',
      access: 'editable',
      secret: true,
      lengths: [0, 1, 16, 32],
      redacted: true,
      set: true,
      value: null,
    },
    { path: 'settings.id', type: 'fixed32', access: 'read-only', value: 9 },
  ],
};
const plan = (reboot: boolean): MtPlan => ({
  section: 'channel.1',
  strategy: reboot ? 'transaction' : 'direct',
  reboot,
  reason: 'r',
  requiresConfirmReboot: reboot,
  autoReconnect: true,
});

test('read routes', () => {
  assert.equal(sectionRoute('config.lora'), 'meshtastic/section?section=config.lora');
  assert.equal(sectionRoute('channel.1', true), 'meshtastic/section?section=channel.1&secrets=1');
});

test('the baseline holds every read value with the revision and local node', () => {
  const b = baselineOf(read, 1234);
  assert.deepEqual(b, {
    values: { 'settings.name': 'old', role: 'DISABLED', 'settings.psk': null, 'settings.id': 9 },
    revision: 'rev-1',
    local: 7,
    readAt: 1234,
  });
});

test('plan and set bodies: changed non-secret fields with their read values; confirm flags only on set', () => {
  const d = withEdit(withEdit(newDraft(baselineOf(read)), 'settings.name', 'smoke'), 'role', 'SECONDARY');
  const p = planBody(read, d);
  assert.deepEqual(p, {
    local: 7,
    section: 'channel.1',
    changes: { 'settings.name': 'smoke', role: 'SECONDARY' },
    expected: { 'settings.name': 'old', role: 'DISABLED' },
    allowSecrets: false,
  });
  assert.deepEqual(setBody(read, d, plan(true)), { ...p, revision: 'rev-1', confirm: true, confirmReboot: true });
  assert.equal(setBody(read, d, plan(false)).confirmReboot, false);
});

test('a secret is sent only when edited, never with an expected value, and opts in with allowSecrets', () => {
  const d = withSecret(withEdit(newDraft(baselineOf(read)), 'settings.name', 'smoke'), 'settings.psk', 'AQ==');
  const p = planBody(read, d);
  assert.deepEqual(p.changes, { 'settings.name': 'smoke', 'settings.psk': 'AQ==' });
  assert.deepEqual(p.expected, { 'settings.name': 'old' });
  assert.equal(p.allowSecrets, true);
  assert.equal(
    planBody(read, withSecret(newDraft(baselineOf(read)), 'settings.psk', '')).allowSecrets,
    false,
    'an empty secret is not a change',
  );
});

test('an edit of a field that is not editable is a programming error, not a silent drop', () => {
  assert.throws(
    () => planBody(read, withEdit(newDraft(baselineOf(read)), 'settings.id', 10)),
    /settings.id is not editable/,
  );
  assert.throws(
    () => planBody(read, withEdit(newDraft(baselineOf(read)), 'nope', 1)),
    /nope is not a field of channel.1/,
  );
});

test('client errors cover edited values and secrets, keyed by field path', () => {
  let d = withEdit(newDraft(baselineOf(read)), 'settings.name', 'x'.repeat(12));
  d = withSecret(d, 'settings.psk', 'AQI=');
  assert.deepEqual(clientErrors(read, d), {
    'settings.name': 'settings.name must be up to 11 bytes (got 12)',
    'settings.psk': 'settings.psk must be exactly 0, 1, 16, 32 bytes (got 2)',
  });
  assert.deepEqual(clientErrors(read, withEdit(newDraft(baselineOf(read)), 'settings.name', 'ok')), {});
});

test('after a restart an unchanged section is written with the revision of the new read', () => {
  const d = withSecret(withEdit(newDraft(baselineOf(read)), 'settings.name', 'smoke'), 'settings.psk', 'AQ==');
  const again = renewed(read, d, { ...read, revision: 'rev-2' });
  assert.deepEqual(setBody(read, again, plan(false)), { ...setBody(read, d, plan(false)), revision: 'rev-2' });
});

test('after a restart a section that differs from the reviewed one is stale and is not written', () => {
  const d = withEdit(newDraft(baselineOf(read)), 'settings.name', 'smoke');
  const changed = (path: string, change: object): SettingsSection => ({
    ...read,
    revision: 'rev-2',
    fields: read.fields.map((f) => (f.path === path ? { ...f, ...change } : f)),
  });
  const stale = (e: Error) => isStale(e.message);
  assert.throws(() => renewed(read, d, changed('settings.name', { value: 'theirs' })), stale, 'the edited setting');
  assert.throws(() => renewed(read, d, changed('role', { value: 'SECONDARY' })), stale, 'another setting');
  assert.throws(() => renewed(read, d, changed('settings.psk', { set: false })), stale, 'a removed secret');
  assert.throws(() => renewed(read, d, { ...read, local: 8 }), stale, 'another radio');
  assert.throws(() => renewed(read, d, { ...read, fields: [] }), stale, 'a missing setting');
  assert.doesNotThrow(() => renewed(read, d, changed('settings.id', { value: 10 })), 'read-only values may move');
});
