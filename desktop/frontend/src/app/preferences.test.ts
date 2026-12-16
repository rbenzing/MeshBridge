// The renderer's mirror of desktop/preferences.go validation (the same cases as preferences_test.go) and the
// start-up loading rules.
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  preferencesProblem,
  parsePreferences,
  loadPreferences,
  savePreferences,
  updatePreferences,
  currentPreferences,
} from './preferences.ts';

const full = {
  version: 1,
  theme: 'dark',
  experienceLevel: 'advanced',
  sidebarCollapsed: true,
  onboarding: { state: 'dismissed', reason: 'existing-data', at: '2026-12-11T10:00:00Z' },
  lastRadio: 'base_2',
  lastByRadio: { base_2: { page: 'configuration', tab: 'radio' } },
  startPage: 'overview',
};

test('valid preferences pass', () => {
  assert.equal(preferencesProblem(full), '');
  assert.equal(preferencesProblem({ version: 1 }), '');
});

test('invalid preferences are refused like Go refuses them', () => {
  const at = '2026-12-11T10:00:00Z';
  const many = Object.fromEntries(Array.from({ length: 33 }, (_, i) => [`r${i}`, { page: 'overview', tab: '' }]));
  const cases: [string, unknown][] = [
    ['array', []],
    ['missing version', { theme: 'dark' }],
    ['wrong version', { version: 2 }],
    ['unknown key', { version: 1, password: 'x' }],
    ['window geometry', { version: 1, window: { x: 0, y: 0, width: 900, height: 700, maximised: false } }],
    ['theme', { version: 1, theme: 'blue' }],
    ['level', { version: 1, experienceLevel: 'expert' }],
    ['start page', { version: 1, startPage: 'messages' }],
    ['sidebar', { version: 1, sidebarCollapsed: 'yes' }],
    ['onboarding state', { version: 1, onboarding: { state: 'started', reason: '', at } }],
    ['onboarding reason', { version: 1, onboarding: { state: 'dismissed', reason: 'a'.repeat(33), at } }],
    ['onboarding text', { version: 1, onboarding: { state: 'dismissed', reason: 'Has Spaces', at } }],
    ['onboarding time', { version: 1, onboarding: { state: 'completed', reason: '', at: 'yesterday' } }],
    ['last radio length', { version: 1, lastRadio: 'r'.repeat(41) }],
    ['last radio chars', { version: 1, lastRadio: 'base station' }],
    ['location radio', { version: 1, lastByRadio: { 'bad id': { page: 'overview', tab: '' } } }],
    ['location page', { version: 1, lastByRadio: { base: { page: 'Overview', tab: '' } } }],
    ['location empty', { version: 1, lastByRadio: { base: { page: '', tab: '' } } }],
    ['location tab', { version: 1, lastByRadio: { base: { page: 'nodes', tab: 't'.repeat(33) } } }],
    ['too many locations', { version: 1, lastByRadio: many }],
  ];
  for (const [name, p] of cases) assert.notEqual(preferencesProblem(p), '', name);
});

test('parsePreferences: {} means defaults; invalid stored JSON throws', () => {
  assert.deepEqual(parsePreferences('{}'), { version: 1 });
  assert.deepEqual(parsePreferences(JSON.stringify(full)), full);
  assert.throws(() => parsePreferences('{"version":1,"theme":"neon"}'), /theme/);
  assert.throws(() => parsePreferences('not json'));
});

type Fake = { GetPreferences?: () => Promise<string>; SetPreferences?: (s: string) => Promise<void> };
function install(desktop: Fake | undefined) {
  (globalThis as { window?: unknown }).window = desktop ? { go: { main: { Desktop: desktop } } } : {};
}

test('loadPreferences degrades to the defaults with a stated reason', async () => {
  install(undefined);
  let r = await loadPreferences();
  assert.deepEqual(r.preferences, { version: 1 });
  assert.match(r.error ?? '', /no preferences binding/);
  install({
    GetPreferences: () => Promise.reject(Error('preferences file is not valid')),
    SetPreferences: async () => {},
  });
  r = await loadPreferences();
  assert.deepEqual(r.preferences, { version: 1 });
  assert.match(r.error ?? '', /could not be read.*not valid/);
  install({ GetPreferences: () => new Promise(() => {}), SetPreferences: async () => {} });
  r = await loadPreferences(50);
  assert.match(r.error ?? '', /no answer within 0.05 s/);
  install({ GetPreferences: async () => JSON.stringify(full), SetPreferences: async () => {} });
  r = await loadPreferences();
  assert.equal(r.error, undefined);
  assert.deepEqual(r.preferences, full);
  assert.deepEqual(currentPreferences(), full);
});

test('savePreferences validates first and keeps the copy only after Go accepted', async () => {
  const sent: string[] = [];
  let refuse = false;
  install({
    GetPreferences: async () => '{}',
    SetPreferences: async (s) => {
      if (refuse) throw Error('refused');
      sent.push(s);
    },
  });
  await assert.rejects(savePreferences({ version: 1, theme: 'neon' } as never), /theme/);
  assert.equal(sent.length, 0);
  await savePreferences({ version: 1, theme: 'light' });
  assert.deepEqual(JSON.parse(sent[0]), { version: 1, theme: 'light' });
  assert.equal(currentPreferences().theme, 'light');
  refuse = true;
  await assert.rejects(savePreferences({ version: 1, theme: 'dark' }), /refused/);
  assert.equal(currentPreferences().theme, 'light');
  install(undefined);
  await assert.rejects(savePreferences({ version: 1 }), /no preferences binding/);
});

test('updatePreferences applies each change to the latest accepted copy, one save at a time', async () => {
  const sent: string[] = [];
  const pending: (() => void)[] = [];
  let refuse = false;
  install({
    GetPreferences: async () => '{}',
    SetPreferences: (s) =>
      new Promise<void>((resolve, reject) =>
        pending.push(() => {
          if (refuse) {
            reject(Error('refused'));
            return;
          }
          sent.push(s);
          resolve();
        }),
      ),
  });
  const reset = savePreferences({ version: 1 });
  pending.shift()!();
  await reset;
  const settle = async () => {
    for (let i = 0; i < 10; i++) await Promise.resolve();
  };
  // Two changes made before Go answers the first: the second must build on the first, not on the copy both started from.
  const theme = updatePreferences((p) => ({ ...p, theme: 'dark' }));
  const page = updatePreferences((p) => ({ ...p, lastRadio: 'base_2' }));
  await settle();
  assert.equal(pending.length, 1, 'the second save waits for the first');
  pending.shift()!();
  await theme;
  await settle();
  pending.shift()!();
  await page;
  assert.deepEqual(JSON.parse(sent.at(-1)!), { version: 1, theme: 'dark', lastRadio: 'base_2' });
  // A refused save leaves the copy as it was and does not block the next change.
  refuse = true;
  const refused = updatePreferences((p) => ({ ...p, theme: 'light' }));
  await settle();
  pending.shift()!();
  await assert.rejects(refused, /refused/);
  refuse = false;
  const next = updatePreferences((p) => ({ ...p, startPage: 'last' }));
  await settle();
  pending.shift()!();
  await next;
  assert.deepEqual(JSON.parse(sent.at(-1)!), { version: 1, theme: 'dark', lastRadio: 'base_2', startPage: 'last' });
  // An invalid change is refused before Go is asked.
  await assert.rejects(
    updatePreferences((p) => ({ ...p, theme: 'neon' }) as never),
    /theme/,
  );
  assert.equal(pending.length, 0);
});
