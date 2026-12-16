import { test } from 'node:test';
import assert from 'node:assert/strict';
import { newDraft, withEdit } from '../state/drafts.ts';
import { meshtasticCatalog } from './catalog/meshtastic.ts';
import {
  disabledReason,
  effectiveValue,
  fieldName,
  hasBit,
  listText,
  panelEntries,
  parseList,
  parseNumber,
  sameNumber,
  withBit,
} from './rows.ts';

const draft = (values: Record<string, unknown>) => newDraft({ values, revision: 'r', local: 1, readAt: 0 });

test('panelEntries lists one section in display order, and channel slots share the channel entries', () => {
  const lora = panelEntries('config.lora');
  assert.ok(lora.length > 0);
  assert.ok(lora.every((e) => e.panel === 'config.lora'));
  assert.deepEqual(
    lora.map((e) => e.order),
    [...lora.map((e) => e.order)].sort((a, b) => a - b),
  );
  assert.deepEqual(
    panelEntries('channel.4').map((e) => e.path),
    panelEntries('channel.0').map((e) => e.path),
  );
});

test('fieldName strips the section and keeps nested channel paths', () => {
  const hop = meshtasticCatalog.find((e) => e.path === 'config.lora.hop_limit')!;
  assert.equal(fieldName('config.lora', hop), 'hop_limit');
  const name = meshtasticCatalog.find((e) => e.path === 'channel.*.settings.name')!;
  assert.equal(fieldName('channel.2', name), 'settings.name');
});

test('effectiveValue prefers the edit and falls back to the radio value', () => {
  let d = draft({ hop_limit: 3 });
  assert.equal(effectiveValue(d, 'hop_limit'), 3);
  d = withEdit(d, 'hop_limit', 5);
  assert.equal(effectiveValue(d, 'hop_limit'), 5);
  assert.equal(effectiveValue(d, 'missing'), undefined);
});

test('a dependency switches a row off with its reason and follows unsent edits', () => {
  const smart = meshtasticCatalog.find((e) => e.path === 'config.position.broadcast_smart_minimum_distance')!;
  assert.ok(smart.dependsOn?.length, 'catalog entry used by this test lost its dependency');
  let d = draft({ position_broadcast_smart_enabled: false });
  assert.equal(disabledReason('config.position', smart, d), smart.dependsOn![0].reason);
  d = withEdit(d, 'position_broadcast_smart_enabled', true);
  assert.equal(disabledReason('config.position', smart, d), undefined);
  const plain = meshtasticCatalog.find((e) => e.path === 'config.lora.hop_limit')!;
  assert.equal(disabledReason('config.lora', plain, draft({})), undefined);
});

test('number and list text', () => {
  assert.equal(parseNumber(' 12 '), 12);
  assert.ok(Number.isNaN(parseNumber('')));
  assert.ok(Number.isNaN(parseNumber('1x')));
  assert.deepEqual(parseList('1, 2 3'), [1, 2, 3]);
  assert.deepEqual(parseList(''), []);
  assert.ok(parseList('1,x').some(Number.isNaN));
  assert.equal(listText([4, 5]), '4, 5');
  assert.equal(listText(undefined), '');
  assert.ok(sameNumber(NaN, NaN));
  assert.ok(!sameNumber(NaN, 1));
});

test('bit flags set and clear single bits and stay unsigned', () => {
  assert.equal(withBit(0, 4, true), 4);
  assert.equal(withBit(5, 4, false), 1);
  assert.equal(withBit(undefined, 1, true), 1);
  assert.equal(withBit(0, 0x80000000, true), 0x80000000);
  assert.ok(hasBit(5, 4));
  assert.ok(!hasBit(5, 2));
  assert.ok(!hasBit(null, 1));
});
