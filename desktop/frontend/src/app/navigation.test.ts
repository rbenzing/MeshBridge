import { test } from 'node:test';
import assert from 'node:assert/strict';
import { rememberPage, pageFor, shortcutFor, startPageFor } from './navigation.ts';
import { preferencesProblem } from './preferences.ts';

const pagesList = ['messages', 'configuration', 'radios'] as const;
type P = (typeof pagesList)[number];
const isPage = (p: string): p is P => (pagesList as readonly string[]).includes(p);

test('rememberPage stores the last page per radio within the preferences limit', () => {
  let m = rememberPage(undefined, 'default', 'messages');
  m = rememberPage(m, 'radio-2', 'configuration');
  m = rememberPage(m, 'default', 'radios');
  assert.deepEqual(m, { 'radio-2': { page: 'configuration', tab: '' }, default: { page: 'radios', tab: '' } });
  for (let i = 0; i < 40; i++) m = rememberPage(m, `r${i}`, 'messages');
  assert.equal(Object.keys(m).length, 32);
  assert.ok(!('default' in m) && 'r39' in m, 'the least recently used radio is forgotten first');
  // The result is always storable.
  assert.equal(preferencesProblem({ version: 1, lastByRadio: m }), '');
});

test('pageFor falls back when nothing or an unknown page is remembered', () => {
  const m = { a: { page: 'configuration', tab: '' }, b: { page: 'overview', tab: '' } };
  assert.equal(pageFor(m, 'a', isPage, 'radios'), 'configuration');
  assert.equal(pageFor(m, 'b', isPage, 'radios'), 'radios');
  assert.equal(pageFor(m, 'c', isPage, 'messages'), 'messages');
  assert.equal(pageFor(undefined, 'a', isPage, 'radios'), 'radios');
});

test('MeshBridge opens with the last page of the radio, or always with the overview when that was chosen', () => {
  const isAny = (p: string): p is string => p !== 'gone';
  const lastByRadio = { a: { page: 'messages', tab: '' }, b: { page: 'gone', tab: '' } };
  assert.equal(startPageFor({ lastByRadio }, 'a', isAny, 'overview'), 'messages');
  assert.equal(startPageFor({ lastByRadio, startPage: 'last' }, 'a', isAny, 'overview'), 'messages');
  assert.equal(startPageFor({ lastByRadio, startPage: 'overview' }, 'a', isAny, 'overview'), 'overview');
  assert.equal(startPageFor({ lastByRadio }, 'b', isAny, 'overview'), 'overview', 'a page that no longer exists');
  assert.equal(startPageFor({}, 'a', isAny, 'overview'), 'overview');
});

const k = (key: string, mods: { ctrl?: boolean; shift?: boolean; alt?: boolean; meta?: boolean } = {}) =>
  shortcutFor({ key, ctrlKey: !!mods.ctrl, shiftKey: !!mods.shift, altKey: !!mods.alt, metaKey: !!mods.meta });

test('shortcutFor maps the global shortcuts', () => {
  assert.deepEqual(k('k', { ctrl: true }), { kind: 'palette' });
  assert.deepEqual(k('K', { ctrl: true }), { kind: 'palette' });
  assert.deepEqual(k('O', { ctrl: true, shift: true }), { kind: 'switcher' });
  assert.deepEqual(k('1', { ctrl: true }), { kind: 'page', index: 0 });
  assert.deepEqual(k('4', { ctrl: true }), { kind: 'page', index: 3 });
  assert.deepEqual(k(',', { ctrl: true }), { kind: 'application', page: 'settings' });
  assert.deepEqual(k('F1'), { kind: 'application', page: 'help' });
  for (const [key, mods] of [
    ['F5', {}],
    ['r', { ctrl: true }],
    ['R', { ctrl: true, shift: true }],
    ['p', { ctrl: true }],
  ] as const)
    assert.deepEqual(k(key, mods), { kind: 'suppress' }, key);
});

test('shortcutFor leaves other keys alone', () => {
  for (const [key, mods] of [
    ['k', {}],
    ['o', { ctrl: true }],
    ['1', {}],
    ['1', { ctrl: true, shift: true }],
    ['k', { ctrl: true, alt: true }],
    ['0', { ctrl: true }],
    ['a', { ctrl: true }],
    ['Enter', { ctrl: true }],
    [',', {}],
    ['F1', { ctrl: true }],
    ['F1', { alt: true }],
    ['P', { ctrl: true, shift: true }],
    ['k', { meta: true }],
  ] as const)
    assert.equal(k(key, mods), undefined, `${JSON.stringify(mods)} ${key}`);
});
