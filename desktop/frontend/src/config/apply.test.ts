// Apply runs write units one after another (docs/ux/05-modes-onboarding-config.md §3.5–3.6): later units are not
// sent after a failure, and nothing that is not a verified readback reads as success.
import test from 'node:test';
import assert from 'node:assert/strict';
import { applySequence, applyMeshtastic, PartlyApplied } from './apply.ts';
import { baselineOf } from './section.ts';
import { newDraft, withEdit } from '../state/drafts.ts';
import type { MtSection, MtPlan, MtResult } from '../bridge/types.ts';

test('units run in order; each reports applying then its result', async () => {
  const seen: string[] = [];
  const results = await applySequence(
    [
      {
        id: 'a',
        apply: async () => {
          seen.push('a');
        },
      },
      {
        id: 'b',
        apply: async () => {
          seen.push('b');
        },
      },
    ],
    (id, state) => seen.push(`${id}:${state}`),
  );
  assert.deepEqual(seen, ['a:applying', 'a', 'a:verified', 'b:applying', 'b', 'b:verified']);
  assert.deepEqual(results, [
    { id: 'a', state: 'verified' },
    { id: 'b', state: 'verified' },
  ]);
});

test('after a failure later units are not sent; unverified and stale outcomes are kept apart', async () => {
  let sentC = false;
  const r = await applySequence([
    { id: 'a', apply: async () => {} },
    {
      id: 'b',
      apply: async () => {
        throw Error('written, unverified: readback failed: link closed');
      },
    },
    {
      id: 'c',
      apply: async () => {
        sentC = true;
      },
    },
  ]);
  assert.equal(sentC, false);
  assert.deepEqual(r, [
    { id: 'a', state: 'verified' },
    {
      id: 'b',
      state: 'unverified',
      outcome: 'unverified',
      message: 'written, unverified: readback failed: link closed',
    },
    { id: 'c', state: 'not-sent' },
  ]);
  const s = await applySequence([
    {
      id: 'x',
      apply: async () => {
        throw Error('hop_limit changed since it was read; refresh before editing');
      },
    },
  ]);
  assert.deepEqual(s, [
    {
      id: 'x',
      state: 'failed',
      outcome: 'stale',
      message: 'hop_limit changed since it was read; refresh before editing',
    },
  ]);
});

const read: MtSection = {
  local: 7,
  revision: 'rev-1',
  section: 'config.lora',
  unknownFields: false,
  fields: [{ path: 'hop_limit', type: 'uint32', access: 'editable', min: 1, max: 7, value: 3 }],
};
const plan: MtPlan = {
  section: 'config.lora',
  strategy: 'direct',
  reboot: false,
  reason: 'r',
  requiresConfirmReboot: false,
  autoReconnect: true,
};
const result = (status: string): MtResult => ({
  section: 'config.lora',
  status,
  rebooted: false,
  plan,
  before: read,
  after: { ...read, revision: 'rev-2', fields: [{ ...read.fields[0], value: 5 }] },
});

test('applyMeshtastic sends the set body and returns the verified result', async () => {
  const calls: [string, unknown][] = [];
  const d = withEdit(newDraft(baselineOf(read)), 'hop_limit', 5);
  const r = await applyMeshtastic(
    async (route, body) => {
      calls.push([route, body]);
      return result('verified');
    },
    read,
    d,
    plan,
  );
  assert.equal(r.after.revision, 'rev-2');
  assert.deepEqual(calls, [
    [
      'meshtastic/section/set',
      {
        local: 7,
        section: 'config.lora',
        changes: { hop_limit: 5 },
        expected: { hop_limit: 3 },
        allowSecrets: false,
        revision: 'rev-1',
        confirm: true,
        confirmReboot: false,
      },
    ],
  ]);
});

test('a result that is not verified is never success', async () => {
  const d = withEdit(newDraft(baselineOf(read)), 'hop_limit', 5);
  await assert.rejects(
    applyMeshtastic(async () => result('queued'), read, d, plan),
    /^Error: written, unverified: the radio answered "queued" instead of a verified readback/,
  );
});

test('the protocol decides how an error ended, and what was already applied is reported', async () => {
  const reported: unknown[] = [];
  const [result] = await applySequence(
    [{ id: 'a', apply: () => Promise.reject(new PartlyApplied(['GPS'], Error('MeshCore session closed'))) }],
    (_, state, failure) => reported.push([state, failure]),
    () => 'unverified',
  );
  const failure = { outcome: 'unverified', message: 'MeshCore session closed', applied: ['GPS'] };
  assert.deepEqual(result, { id: 'a', state: 'unverified', ...failure });
  assert.deepEqual(reported, [
    ['applying', undefined],
    ['unverified', failure],
  ]);
});
