import test from 'node:test';
import assert from 'node:assert/strict';
import { resolveTheme, isThemePreference, applyTheme } from './theme.ts';

test('resolveTheme follows the preference, and the system for "system"', () => {
  assert.equal(resolveTheme('system', true), 'light');
  assert.equal(resolveTheme('system', false), 'dark');
  assert.equal(resolveTheme('light', false), 'light');
  assert.equal(resolveTheme('dark', true), 'dark');
  for (const v of ['system', 'light', 'dark']) assert.equal(isThemePreference(v), true);
  for (const v of ['', 'Dark', null, undefined, 1]) assert.equal(isThemePreference(v), false);
});

function fakeMedia(matches: boolean) {
  const listeners = new Set<() => void>();
  return {
    matches,
    listeners,
    addEventListener: (_: 'change', f: () => void) => {
      listeners.add(f);
    },
    removeEventListener: (_: 'change', f: () => void) => {
      listeners.delete(f);
    },
    flip() {
      this.matches = !this.matches;
      for (const f of listeners) f();
    },
  };
}

test('applyTheme sets data-theme and follows the system only while the preference is "system"', () => {
  const root = { dataset: {} as Record<string, string> } as unknown as HTMLElement;
  const media = fakeMedia(false);
  applyTheme('system', root, media);
  assert.equal(root.dataset.theme, 'dark');
  media.flip();
  assert.equal(root.dataset.theme, 'light');
  applyTheme('dark', root, media);
  assert.equal(root.dataset.theme, 'dark');
  assert.equal(media.listeners.size, 0);
  media.flip();
  assert.equal(root.dataset.theme, 'dark');
  applyTheme('light', root, media);
  assert.equal(root.dataset.theme, 'light');
});
