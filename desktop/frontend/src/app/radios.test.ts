import { test } from 'node:test';
import assert from 'node:assert/strict';
import { firmwareLabel, radioStatus, radioSummary, statusText, transportLabel } from './radios.ts';
import type { Radio } from '../bridge/types.ts';

const radio = (over: Partial<Radio> = {}, spec: Partial<Radio['spec']> = {}): Radio => ({
  id: 'r',
  spec: { kind: 'serial', address: 'COM5', baud: 115200, protocol: 'meshtastic', ...spec },
  connected: false,
  ready: false,
  auto: false,
  retrying: false,
  ...over,
});

test('radioStatus maps session flags to the status dot', () => {
  assert.equal(radioStatus(undefined), 'disconnected');
  assert.equal(radioStatus(radio()), 'disconnected');
  assert.equal(radioStatus(radio({ lastError: 'port gone' })), 'error');
  assert.equal(radioStatus(radio({ connected: true })), 'synchronizing');
  assert.equal(radioStatus(radio({ connected: true, ready: true })), 'connected');
  // A raw console has no synchronization step.
  assert.equal(radioStatus(radio({ connected: true }, { protocol: 'raw' })), 'connected');
  // Reconnecting wins over a stale connected flag and over the last error.
  assert.equal(radioStatus(radio({ connected: true, retrying: true, lastError: 'x' })), 'reconnecting');
});

test('transportLabel names each transport', () => {
  assert.equal(transportLabel(radio().spec), 'USB COM5');
  assert.equal(transportLabel(radio({}, { address: ' ' }).spec), 'USB');
  assert.equal(transportLabel(radio({}, { kind: 'tcp', address: '192.0.2.1:4403' }).spec), 'Network 192.0.2.1:4403');
  assert.equal(transportLabel(radio({}, { kind: 'ble-native', address: 'AA:BB' }).spec), 'Bluetooth');
  assert.equal(transportLabel(radio({}, { kind: 'ble', address: 'x' }).spec), 'Bluetooth');
  assert.equal(transportLabel(radio({}, { kind: 'simulator', address: 'smoke-mt' }).spec), 'Simulator');
  assert.equal(transportLabel(radio({}, { kind: 'future' }).spec), 'future');
});

test('radioSummary shows firmware and transport only while connected or reconnecting', () => {
  assert.equal(radioSummary(undefined), 'Not connected');
  assert.equal(radioSummary(radio()), 'Not connected');
  assert.equal(radioSummary(radio({ connected: true })), 'Meshtastic · USB COM5');
  assert.equal(
    radioSummary(radio({ retrying: true }, { protocol: 'meshcore', kind: 'ble-native' })),
    'MeshCore · Bluetooth',
  );
  assert.equal(
    radioSummary(radio({ connected: true }, { protocol: 'raw', kind: 'simulator' })),
    'Raw console · Simulator',
  );
});

test('statusText names the state in words, also for a radio that saves power', () => {
  assert.equal(statusText(radio()), 'Not connected');
  assert.equal(statusText(radio({ connected: true })), 'Synchronizing');
  assert.equal(statusText(radio({ connected: true, asleep: true })), 'Asleep');
  assert.equal(statusText(radio({ lastError: 'x' })), 'Connection failed');
  assert.equal(firmwareLabel('meshcore'), 'MeshCore');
});
