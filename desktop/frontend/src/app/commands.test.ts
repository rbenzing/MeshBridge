import { test } from 'node:test';
import assert from 'node:assert/strict';
import { buildCommands, type CommandSources } from './commands.ts';
import type { Radio } from '../bridge/types.ts';
import { rankCommands } from '../ui/commandRank.ts';
import { meshcoreCatalog } from '../config/catalog/meshcore.ts';
import { meshtasticCatalog } from '../config/catalog/meshtastic.ts';

const radio = (id: string, connected = false): Radio => ({
  id,
  spec: { kind: 'simulator', address: '', baud: 115200, protocol: 'meshtastic' },
  connected,
  ready: connected,
  auto: false,
  retrying: false,
});
function sources(over: Partial<CommandSources> = {}) {
  const calls: string[] = [];
  const s: CommandSources = {
    pages: [
      { id: 'messages', title: 'Messages', icon: 'message-square', group: 'workspace' },
      { id: 'nodes', title: 'Nodes & map', icon: 'map', group: 'workspace', aliases: ['contacts'] },
      { id: 'radios', title: 'Radios', icon: 'radio', group: 'application' },
      { id: 'help', title: 'Help', icon: 'circle-help', group: 'application', shortcut: 'F1' },
    ],
    radios: [radio('default', true), radio('radio-2')],
    active: 'default',
    notifications: { enabled: false },
    onPage: (id) => calls.push('page ' + id),
    onSetting: (path) => calls.push('setting ' + path),
    onRadio: (id) => calls.push('radio ' + id),
    onAddRadio: () => calls.push('add'),
    onSetup: () => calls.push('setup'),
    onTheme: (t) => calls.push('theme ' + t),
    onNotifications: () => calls.push('notifications'),
    ...over,
  };
  return { commands: buildCommands(s), calls };
}

test('Go to lists every page with its location and shortcut', () => {
  const { commands, calls } = sources();
  const goTo = commands.filter((c) => c.group === 'Go to');
  assert.deepEqual(
    goTo.map((c) => [c.label, c.location, c.shortcut]),
    [
      ['Messages', 'Selected radio', 'Ctrl+1'],
      ['Nodes & map', 'Selected radio', 'Ctrl+2'],
      ['Radios', 'Application', undefined],
      ['Help', 'Application', 'F1'],
    ],
  );
  assert.equal(rankCommands(commands, 'contacts')[0].id, 'page:nodes', 'a page is found by its other words');
  goTo[1].run();
  assert.deepEqual(calls, ['page nodes']);
});

test('Radios offers every other session and waits while another action runs', () => {
  let { commands, calls } = sources();
  const radios = commands.filter((c) => c.group === 'Radios');
  assert.deepEqual(
    radios.map((c) => [c.label, c.location, c.disabledReason]),
    [['Switch to radio-2', 'Not connected', undefined]],
  );
  radios[0].run();
  assert.deepEqual(calls, ['radio radio-2']);
  ({ commands } = sources({ busyReason: 'Another action is running' }));
  assert.equal(commands.find((c) => c.id === 'radio:radio-2')?.disabledReason, 'Another action is running');
});

test('Actions add a radio, set the theme and toggle notifications', () => {
  const { commands, calls } = sources();
  for (const id of ['action:add-radio', 'action:theme-dark', 'action:notifications'])
    commands.find((c) => c.id === id)!.run();
  assert.deepEqual(calls, ['add', 'theme dark', 'notifications']);
  assert.equal(commands.find((c) => c.id === 'action:notifications')?.label, 'Turn native notifications on');
  assert.equal(
    sources({ notifications: { enabled: true } }).commands.find((c) => c.id === 'action:notifications')?.label,
    'Turn native notifications off',
  );
  assert.equal(
    sources({ notifications: undefined }).commands.find((c) => c.id === 'action:notifications')?.disabledReason,
    'Notification settings are not loaded yet',
  );
});

test('Settings lists every Meshtastic setting with its place and opens it', () => {
  const { commands, calls } = sources();
  const settings = commands.filter((c) => c.group === 'Settings'),
    hop = settings.find((c) => c.id === 'setting:config.lora.hop_limit')!;
  assert.equal(settings.length, meshtasticCatalog.length);
  assert.deepEqual(
    [hop.label, hop.location, hop.advanced, hop.disabledReason],
    ['Hop limit', 'Configuration › Radio › LoRa radio', false, undefined],
  );
  hop.run();
  assert.deepEqual(calls, ['setting config.lora.hop_limit']);
  for (const query of ['hop limit', 'hop_limit', 'config.lora.hop'])
    assert.equal(rankCommands(commands, query)[0].id, hop.id, query);
  assert.equal(rankCommands(commands, 'dark theme')[0].id, 'action:theme-dark');
  assert.equal(rankCommands(commands, 'messages')[0].id, 'page:messages');
});

test('Settings need a connected radio, and follow its protocol', () => {
  const of = (r: Radio) => sources({ radios: [r] }).commands.filter((c) => c.group === 'Settings');
  const speaking = (protocol: Radio['spec']['protocol'], connected = true) => {
    const r = radio('default', connected);
    return { ...r, spec: { ...r.spec, protocol } };
  };
  const offline = of(speaking('meshtastic', false));
  assert.ok(offline.length > 0 && offline.every((c) => c.disabledReason === 'Connect the radio first'));
  const core = of(speaking('meshcore'));
  assert.equal(core.length, meshcoreCatalog.length);
  assert.equal(core.find((c) => c.id === 'setting:modem.sf')?.location, 'Configuration › Radio › Modem');
  assert.deepEqual(of(speaking('raw')), []);
});
