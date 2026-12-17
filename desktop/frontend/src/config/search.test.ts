import test from 'node:test';
import assert from 'node:assert/strict';
import { meshtasticCatalog } from './catalog/meshtastic.ts';
import { matchesPerTab, meshcoreSearch, meshtasticSearch } from './search.ts';

const {
  bestFirst,
  level: matchLevel,
  location: settingLocation,
  match: matchSettings,
  ordered: orderedSettings,
} = meshtasticSearch;
const paths = (query: string) => matchSettings(query).map((e) => e.path);
const entry = (path: string) => meshtasticCatalog.find((e) => e.path === path)!;

test('every catalog setting can be found, once, in page order', () => {
  assert.equal(orderedSettings.length, meshtasticCatalog.length);
  assert.equal(new Set(orderedSettings).size, meshtasticCatalog.length);
  assert.equal(orderedSettings[0].tab, 'general');
  assert.equal(orderedSettings.at(-1)!.tab, 'modules');
  for (const e of meshtasticCatalog) assert.ok(matchSettings(e.path).includes(e), e.path);
});

test('labels, raw paths, option labels and the group name find settings', () => {
  assert.ok(paths('Hop limit').includes('config.lora.hop_limit'));
  assert.ok(paths('hop_limit').includes('config.lora.hop_limit'));
  assert.ok(paths('long fast').includes('config.lora.modem_preset'));
  assert.ok(
    matchSettings('telemetry').filter((e) => e.panel === 'module.telemetry').length ===
      meshtasticCatalog.filter((e) => e.panel === 'module.telemetry').length,
  );
});

test('every word must match, in any order and case; an empty query finds nothing', () => {
  assert.ok(paths('LIMIT hop').includes('config.lora.hop_limit'));
  assert.deepEqual(paths('hop zzzz'), []);
  assert.deepEqual(paths('   '), []);
});

test('matches are counted per tab', () => {
  const found = matchSettings('bluetooth'),
    counts = matchesPerTab(found);
  assert.ok((counts.connectivity ?? 0) > 0);
  assert.equal(
    Object.values(counts).reduce((n, c) => n + c, 0),
    found.length,
  );
  assert.deepEqual(matchesPerTab([]), {});
});

test('locations name the tab and the panel without repeating a name', () => {
  assert.equal(settingLocation(entry('config.lora.hop_limit')), 'Configuration › Radio › LoRa radio');
  assert.equal(settingLocation(entry('config.position.gps_mode')), 'Configuration › Position');
  assert.equal(settingLocation(entry('channel.*.settings.name')), 'Configuration › Channels › Channel 0');
});

test('the most direct match comes first: the group, then names on screen, other names and help', () => {
  const first = (query: string) => bestFirst(matchSettings(query), query)[0];
  assert.equal(first('position').tab, 'position');
  assert.equal(first('hop').path, 'config.lora.hop_limit');
  assert.equal(first('bluetooth').panel, 'config.bluetooth');
  assert.equal(matchLevel(entry('config.lora.hop_limit'), 'hop limit'), 1);
  assert.equal(matchLevel(entry('config.lora.hop_limit'), 'hop_limit'), 2);
  assert.equal(matchLevel(entry('config.lora.modem_preset'), 'long fast'), 2);
  const found = matchSettings('position');
  assert.deepEqual(new Set(bestFirst(found, 'position')), new Set(found), 'nothing is lost');
});

test('MeshCore settings are found by their names and by the firmware’s own words', () => {
  const first = (query: string) => meshcoreSearch.bestFirst(meshcoreSearch.match(query), query)[0]?.path;
  assert.equal(first('client repeat'), 'repeat.clientRepeat');
  assert.equal(first('path hash'), 'repeat.pathHashMode');
  assert.equal(first('airtime'), 'tuning.airtimeFactor');
  assert.equal(first('sync clock'), 'clock.clock');
  assert.equal(
    meshcoreSearch.location(meshcoreSearch.ordered.find((e) => e.path === 'channel.*.secret')!),
    'Configuration › Channels › Channel 0',
  );
});
