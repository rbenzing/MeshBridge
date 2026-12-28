// Draft rules of docs/ux/05-modes-onboarding-config.md §3.3: dirty tracking, editing back, secrets, rebase.
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  newDraft,
  withEdit,
  withSecret,
  dirtyPaths,
  rebase,
  acknowledgeConflicts,
  sameValue,
  draftKey,
  draftStore,
  setDraft,
  updateDraft,
  draftsFor,
  dropDrafts,
  unsavedCount,
  afterApply,
} from './drafts.ts';

const base = (values: Record<string, unknown>, revision = 'r1') => ({ values, revision, local: 7, readAt: 1000 });

test('sameValue compares values deeply, including lists and objects', () => {
  assert.equal(sameValue([1, 2], [1, 2]), true);
  assert.equal(sameValue([1, 2], [2, 1]), false);
  assert.equal(sameValue({ a: 1 }, { a: 1 }), true);
  assert.equal(sameValue('LONG_FAST', 'LONG_FAST'), true);
  assert.equal(sameValue(0, false), false);
});

test('an edit makes the field dirty; editing back to the baseline clears it', () => {
  let d = newDraft(base({ hop_limit: 3, modem_preset: 'LONG_FAST' }));
  assert.deepEqual(dirtyPaths(d), []);
  d = withEdit(d, 'hop_limit', 5);
  assert.deepEqual(dirtyPaths(d), ['hop_limit']);
  assert.equal(d.edits.hop_limit, 5);
  d = withEdit(d, 'hop_limit', 3);
  assert.deepEqual(dirtyPaths(d), []);
  assert.equal('hop_limit' in d.edits, false);
  d = withEdit(d, 'ignore_incoming', [1]);
  d = withEdit(d, 'ignore_incoming', [1]);
  assert.deepEqual(dirtyPaths(d), ['ignore_incoming']);
});

test('secret edits count only when non-empty and never touch the baseline values', () => {
  let d = newDraft(base({ 'settings.psk': null }));
  d = withSecret(d, 'settings.psk', 'AQ==');
  assert.deepEqual(dirtyPaths(d), ['settings.psk']);
  d = withSecret(d, 'settings.psk', '');
  assert.deepEqual(dirtyPaths(d), []);
  d = withSecret(d, 'settings.psk', undefined);
  assert.equal('settings.psk' in d.secretEdits, false);
});

test('rebase keeps edits silently when the radio value did not change, and marks conflicts when it did', () => {
  let d = withEdit(
    withEdit(newDraft(base({ hop_limit: 3, tx_enabled: true, modem_preset: 'LONG_FAST' })), 'hop_limit', 5),
    'modem_preset',
    'SHORT_FAST',
  );
  d = withSecret(d, 'settings.psk', 'AQ==');
  d = rebase(d, base({ hop_limit: 3, tx_enabled: false, modem_preset: 'MEDIUM_FAST' }, 'r2'));
  assert.equal(d.baseline.revision, 'r2');
  assert.deepEqual(d.edits, { hop_limit: 5, modem_preset: 'SHORT_FAST' });
  assert.deepEqual(d.conflicts, { modem_preset: 'MEDIUM_FAST' }, 'only the edited field the radio changed');
  assert.deepEqual(d.secretEdits, { 'settings.psk': 'AQ==' });
  // A later re-read with the same values keeps the recorded conflict until it is acknowledged.
  d = rebase(d, base({ hop_limit: 3, tx_enabled: false, modem_preset: 'MEDIUM_FAST' }, 'r3'));
  assert.deepEqual(d.conflicts, { modem_preset: 'MEDIUM_FAST' });
  d = acknowledgeConflicts(d);
  assert.deepEqual(d.conflicts, {});
  assert.deepEqual(d.edits, { hop_limit: 5, modem_preset: 'SHORT_FAST' });
});

test('rebase drops an edit the radio now already holds, with its conflict', () => {
  let d = withEdit(newDraft(base({ hop_limit: 3 })), 'hop_limit', 5);
  d = rebase(d, base({ hop_limit: 4 }, 'r2'));
  assert.deepEqual(d.conflicts, { hop_limit: 4 });
  d = rebase(d, base({ hop_limit: 5 }, 'r3'));
  assert.deepEqual(d.edits, {});
  assert.deepEqual(d.conflicts, {});
});

test('editing a conflicting field back to the new radio value clears the conflict', () => {
  let d = rebase(withEdit(newDraft(base({ hop_limit: 3 })), 'hop_limit', 5), base({ hop_limit: 4 }, 'r2'));
  d = withEdit(d, 'hop_limit', 4);
  assert.deepEqual(d.edits, {});
  assert.deepEqual(d.conflicts, {});
});

test('the store keys drafts by radio and unit, and counts unsaved fields per radio', () => {
  assert.equal(draftKey('base', 'mt:config.lora'), 'base|mt:config.lora');
  setDraft('base', 'mt:config.lora', withEdit(newDraft(base({ hop_limit: 3 })), 'hop_limit', 5));
  setDraft('base', 'mt:owner', withSecret(withEdit(newDraft(base({ long_name: 'A' })), 'long_name', 'B'), 'x', 's'));
  setDraft('other', 'mt:config.lora', withEdit(newDraft(base({ hop_limit: 3 })), 'hop_limit', 6));
  assert.deepEqual(Object.keys(draftsFor('base')).sort(), ['mt:config.lora', 'mt:owner']);
  assert.equal(unsavedCount('base'), 3);
  assert.equal(unsavedCount('other'), 1);
  updateDraft('base', 'mt:config.lora', (d) => withEdit(d, 'hop_limit', 3));
  assert.equal(unsavedCount('base'), 2);
  setDraft('base', 'mt:owner', undefined);
  assert.deepEqual(Object.keys(draftsFor('base')), ['mt:config.lora']);
  updateDraft('base', 'mt:missing', (d) => withEdit(d, 'x', 1));
  assert.equal('base|mt:missing' in draftStore.get(), false, 'updating a missing draft does nothing');
});

test('after a verified write, what was sent is done and what was entered meanwhile stays unsent', () => {
  const read = (values: Record<string, unknown>, revision: string) => ({ values, revision, local: 1, readAt: 0 });
  const sent = withSecret(withEdit(newDraft(read({ hop: 3, power: 20 }, 'r1')), 'hop', 5), 'psk', 'AAAA');
  assert.deepEqual(
    afterApply(sent, sent, read({ hop: 5, power: 20 }, 'r2')),
    newDraft(read({ hop: 5, power: 20 }, 'r2')),
  );
  const meanwhile = withSecret(withEdit(withEdit(sent, 'hop', 6), 'power', 10), 'psk', 'BBBB');
  const left = afterApply(meanwhile, sent, read({ hop: 5, power: 20 }, 'r2'));
  assert.deepEqual(left.edits, { hop: 6, power: 10 });
  assert.deepEqual(left.secretEdits, { psk: 'BBBB' });
  assert.deepEqual(left.conflicts, {}, 'the write itself is not a conflict');
  assert.equal(left.baseline.revision, 'r2');
  const other = afterApply(withEdit(sent, 'power', 10), sent, read({ hop: 5, power: 30 }, 'r2'));
  assert.deepEqual(other.conflicts, { power: 30 }, 'a change by someone else still is');
});

test('a draft does not move to another radio that answers under the same session', () => {
  const d = withSecret(
    withEdit(newDraft({ values: { hop: 3 }, revision: 'r1', local: 1, readAt: 0 }), 'hop', 5),
    'psk',
    'AAAA',
  );
  const next = { values: { hop: 3 }, revision: 'r9', local: 2, readAt: 0 };
  assert.deepEqual(rebase(d, next), newDraft(next));
});

test('a verified write is done, also where the read-back cannot show it', () => {
  // A deleted channel: "delete" is never read back as true.
  const sent = withEdit(newDraft(base({ name: 'Team', delete: false })), 'delete', true);
  assert.deepEqual(dirtyPaths(afterApply(sent, sent, base({ name: '', delete: false }, 'r2'))), []);
});

test('drafts can be limited to the units of one protocol', () => {
  draftStore.set(() => ({}));
  setDraft('base', 'mt:owner', withEdit(newDraft(base({ a: 1 })), 'a', 2));
  setDraft('base', 'mc:name', withEdit(newDraft(base({ a: 1 })), 'a', 2));
  assert.deepEqual(Object.keys(draftsFor('base', undefined, 'mc:')), ['mc:name']);
  assert.equal(unsavedCount('base', undefined, 'mt:'), 1);
  assert.equal(unsavedCount('base'), 2);
});

test('removing a radio drops its drafts and no others', () => {
  setDraft('gone', 'mt:owner', withEdit(newDraft(base({ long_name: 'a' })), 'long_name', 'b'));
  setDraft('gone-2', 'mt:owner', withEdit(newDraft(base({ long_name: 'a' })), 'long_name', 'b'));
  dropDrafts('gone');
  assert.equal(unsavedCount('gone'), 0);
  assert.equal(unsavedCount('gone-2'), 1);
  const before = draftStore.get();
  dropDrafts('gone');
  assert.equal(draftStore.get(), before, 'nothing to drop, nothing to redraw');
});
