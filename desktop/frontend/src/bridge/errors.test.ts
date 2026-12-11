// Characterisation tests with the exact server texts (internal/session, internal/protocol, internal/transport).
import test from 'node:test';
import assert from 'node:assert/strict';
import {isUnverified,needsKey,remoteError,bleProblem,remoteTimeoutSeconds} from './errors.ts';

test('isUnverified matches the session error and its wrapped forms only',()=>{
 assert.equal(isUnverified('written, unverified'),true); // internal/session/meshtastic_settings.go ErrUnverified
 assert.equal(isUnverified('config.position: written, unverified: radio did not reconnect'),true);
 assert.equal(isUnverified('Verified config.position'),false);
 assert.equal(isUnverified(''),false);
});

test('needsKey matches both one-byte-key refusals',()=>{
 assert.equal(needsKey('enabling this channel with its stored key would make it unencrypted (one-byte key 0); set an explicit settings.psk (allowSecrets)'),true);
 assert.equal(needsKey('enabling this channel with its stored key would use the publicly known default key #1; set an explicit settings.psk (allowSecrets)'),true);
 assert.equal(needsKey('settings.psk must be exactly 0, 1, 16, 32 bytes (got 3)'),false);
});

test('remoteError marks timeouts as unknown outcomes and passes other errors through',()=>{
 const e='no response from remote node before timeout'; // internal/protocol/meshcore/remote.go
 assert.equal(remoteError(e),`No response from remote node (timed out). The outcome is unknown; refresh before retrying. (${e})`);
 for(const t of ['context deadline exceeded','request timed out','Timeout'])assert.match(remoteError(t),/^No response from remote node/);
 assert.equal(remoteError('remote node rejected the login'),'remote node rejected the login');
 assert.equal(remoteTimeoutSeconds,160);
});

test('bleProblem classifies every internal/transport Bluetooth error',()=>{
 const cases:[string,string][]=[
  ['Bluetooth pairing required or authentication failed; pair the radio in the operating system Bluetooth settings (enter the PIN there) and connect again','Pairing required'],
  ['radio does not expose the expected firmware GATT profile','Firmware profile mismatch'],
  ['GATT service not found','Firmware profile mismatch'],
  ['GATT characteristic not found','Firmware profile mismatch'],
  ['Bluetooth link lost','Bluetooth link lost'],
  ['payload exceeds the Bluetooth write bound','Payload too large'],
  ['radio sent a GATT value larger than the firmware frame bound; link closed','Payload too large'],
  ['Bluetooth scan ended by the operating system (adapter off or unavailable): device not ready','Bluetooth adapter off or unavailable'],
  ['Bluetooth operation timed out; outcome unknown and not retried; link closed','Bluetooth operation timed out'],
  ['native Bluetooth is not supported on this operating system','Native Bluetooth unsupported'],
 ];
 for(const [error,title] of cases)assert.equal(bleProblem(error)?.title,title,error);
 assert.equal(bleProblem(undefined),undefined);
 assert.equal(bleProblem(''),undefined);
 assert.equal(bleProblem('serial port busy'),undefined);
});
