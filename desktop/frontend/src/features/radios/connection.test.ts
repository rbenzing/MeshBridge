import test from 'node:test';
import assert from 'node:assert/strict';
import type { Profile, Radio } from '../../bridge/types.ts';
import {
  addressProblem,
  connectPlan,
  connectionOf,
  firmwareChoices,
  nameProblem,
  networkAddress,
  newConnection,
  portLabel,
  signalText,
  suggestName,
  toSpec,
  withKind,
  type Connection,
} from './connection.ts';

const connection = (over: Partial<Connection>): Connection => ({ ...newConnection(), ...over });

test('connectionOf keeps a known connection and starts a new one for a radio that never had any', () => {
  const spec = { kind: 'tcp', address: '192.0.2.7:4403', baud: 0, protocol: 'meshtastic' } as const;
  assert.deepEqual(connectionOf(spec, false), { ...spec, baud: 115200, auto: false });
  // The backend reports an empty spec for a session that was never connected.
  assert.deepEqual(connectionOf({ kind: '', address: '', baud: 0, protocol: 'raw' }, false), newConnection());
  assert.deepEqual(connectionOf(undefined, false), newConnection());
  // A browser lease ("ble") cannot be opened from the desktop.
  assert.deepEqual(connectionOf({ kind: 'ble', address: 'x', baud: 0, protocol: 'meshcore' }, false), newConnection());
});

test('firmware the backend always refuses for a connection is not offered', () => {
  const offered = (kind: Connection['kind']) => firmwareChoices(kind).map((f) => f.value);
  assert.deepEqual(offered('serial'), ['meshtastic', 'meshcore', 'raw']);
  assert.deepEqual(offered('ble-native'), ['meshtastic', 'meshcore']); // "BLE requires mesh firmware"
  assert.deepEqual(offered('tcp'), ['meshtastic', 'raw']); // "MeshCore TCP not supported"
});

test('withKind drops the address and replaces only firmware that is not offered', () => {
  const core = connection({ address: 'COM5', baud: 9600, protocol: 'meshcore' });
  assert.deepEqual(withKind(core, 'ble-native'), { ...core, kind: 'ble-native', address: '', baud: 115200 });
  assert.equal(withKind(core, 'tcp').protocol, 'meshtastic');
  assert.equal(withKind(connection({ protocol: 'raw' }), 'ble-native').protocol, 'meshtastic');
  assert.equal(withKind(core, 'serial'), core);
});

test('networkAddress adds the usual port only where none is given', () => {
  for (const [typed, want] of [
    ['192.0.2.7', '192.0.2.7:4403'],
    [' radio.local ', 'radio.local:4403'],
    ['radio.local:9000', 'radio.local:9000'],
    ['::1', '[::1]:4403'],
    ['[::1]', '[::1]:4403'],
    ['[::1]:9000', '[::1]:9000'],
    ['', ''],
  ])
    assert.equal(networkAddress(typed), want, typed);
});

test('addressProblem says what is missing for each kind', () => {
  const problem = (kind: Connection['kind'], address: string) => addressProblem(connection({ kind, address }));
  assert.match(problem('serial', ' ')!, /USB port/);
  assert.equal(problem('serial', 'COM5'), undefined);
  assert.match(problem('ble-native', '')!, /Search/);
  assert.match(problem('ble-native', 'AA:BB')!, /looks like/);
  assert.equal(problem('ble-native', 'AA:BB:CC:DD:EE:FF'), undefined);
  assert.match(problem('tcp', '')!, /address/);
  for (const port of ['0', '65536', 'x', '']) assert.match(problem('tcp', 'radio.local:' + port)!, /port/, port);
  assert.match(problem('tcp', 'my radio')!, /host name/);
  assert.match(problem('tcp', ':4403')!, /host name/);
  for (const ok of ['192.0.2.7', 'radio.local:4403', '::1', '[::1]:9000']) assert.equal(problem('tcp', ok), undefined);
  assert.equal(problem('simulator', ''), undefined);
});

test('toSpec sends the address the backend expects and leaves out the form’s own fields', () => {
  assert.deepEqual(toSpec(connection({ kind: 'tcp', address: ' 192.0.2.7 ' }), 'base'), {
    kind: 'tcp',
    address: '192.0.2.7:4403',
    baud: 115200,
    protocol: 'meshtastic',
  });
  assert.equal(toSpec(connection({ address: ' COM5 ' }), 'base').address, 'COM5');
});

test('a simulated radio without a name takes the one in the list, so that it survives a restart', () => {
  assert.equal(toSpec(connection({ kind: 'simulator' }), 'base').address, 'base');
  assert.equal(toSpec(connection({ kind: 'simulator', address: 'demo' }), 'base').address, 'demo');
});

test('names follow the backend rule and must be free', () => {
  assert.equal(nameProblem('base_1-a', ['default']), undefined);
  assert.equal(nameProblem('x'.repeat(40), []), undefined);
  for (const bad of ['', 'my radio', 'x'.repeat(41), 'Füchse']) assert.ok(nameProblem(bad, []), bad);
  assert.match(nameProblem('default', ['default'])!, /Another radio/);
  assert.equal(suggestName(['default']), 'radio-2');
  assert.equal(suggestName(['default', 'radio-2', 'radio-3']), 'radio-4');
});

test('a saved connection uses the radio of its name again (decision D5)', () => {
  const saved: Profile = { name: 'base', spec: toSpec(newConnection(), 'base'), auto: true };
  const radio = (over: Partial<Radio>): Radio[] => [
    { id: 'base', spec: saved.spec, connected: false, ready: false, auto: false, retrying: false, ...over },
  ];
  assert.equal(connectPlan(saved, []), 'add');
  assert.equal(connectPlan(saved, radio({})), 'connect');
  assert.equal(connectPlan(saved, radio({ connected: true })), 'select');
  assert.equal(connectPlan(saved, radio({ retrying: true })), 'select');
});

test('ports and signals read as words', () => {
  assert.equal(
    portLabel({ address: 'COM5', name: 'Silicon Labs CP210x USB to UART Bridge (COM5)' }),
    'COM5 · Silicon Labs CP210x USB to UART Bridge',
  );
  assert.equal(portLabel({ address: 'COM5', name: 'COM5' }), 'COM5');
  assert.equal(portLabel({ address: 'COM5', name: '' }), 'COM5');
  assert.equal(signalText(-60), 'Strong signal (-60 dBm)');
  assert.equal(signalText(-80), 'Fair signal (-80 dBm)');
  assert.equal(signalText(-100), 'Weak signal (-100 dBm)');
});
