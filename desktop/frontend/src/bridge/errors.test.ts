// Characterisation tests with the exact server texts (internal/session, internal/protocol, internal/transport).
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  isUnverified,
  isStale,
  needsKey,
  coreOutcome,
  plainCoreRefusal,
  plainRefusal,
  writeOutcome,
  errorField,
  remoteError,
  bleProblem,
  remoteTimeoutSeconds,
} from './errors.ts';

test('isUnverified matches the session error and its wrapped forms only', () => {
  assert.equal(isUnverified('written, unverified'), true); // internal/session/meshtastic_settings.go ErrUnverified
  assert.equal(isUnverified('config.position: written, unverified: radio did not reconnect'), true);
  assert.equal(isUnverified('Verified config.position'), false);
  assert.equal(isUnverified(''), false);
});

test('needsKey matches both one-byte-key refusals', () => {
  assert.equal(
    needsKey(
      'enabling this channel with its stored key would make it unencrypted (one-byte key 0); set an explicit settings.psk (allowSecrets)',
    ),
    true,
  );
  assert.equal(
    needsKey(
      'enabling this channel with its stored key would use the publicly known default key #1; set an explicit settings.psk (allowSecrets)',
    ),
    true,
  );
  assert.equal(needsKey('settings.psk must be exactly 0, 1, 16, 32 bytes (got 3)'), false);
});

test('remoteError marks timeouts as unknown outcomes and puts common refusals in plain words', () => {
  // The first text is internal/protocol/meshcore/remote.go errRemoteTimeout.
  for (const t of ['no response from remote node before timeout', 'context deadline exceeded', 'Timeout'])
    assert.match(remoteError(t), /did not answer in time. It may or may not have acted/, t);
  assert.match(remoteError('remote node rejected the login'), /refused the login/);
  assert.match(remoteError('remote setting changed; refresh before editing'), /changed on the node after you read it/);
  assert.equal(remoteError('remote node rejected the setting'), 'remote node rejected the setting');
  assert.equal(remoteTimeoutSeconds, 160);
});

test('bleProblem classifies every internal/transport Bluetooth error', () => {
  const cases: [string, string][] = [
    [
      'Bluetooth pairing required or authentication failed; pair the radio in the operating system Bluetooth settings (enter the PIN there) and connect again',
      'Pairing required',
    ],
    ['radio does not expose the expected firmware GATT profile', 'Firmware profile mismatch'],
    ['GATT service not found', 'Firmware profile mismatch'],
    ['GATT characteristic not found', 'Firmware profile mismatch'],
    ['Bluetooth link lost', 'Bluetooth link lost'],
    ['payload exceeds the Bluetooth write bound', 'Payload too large'],
    ['radio sent a GATT value larger than the firmware frame bound; link closed', 'Payload too large'],
    [
      'Bluetooth scan ended by the operating system (adapter off or unavailable): device not ready',
      'Bluetooth adapter off or unavailable',
    ],
    ['Bluetooth operation timed out; outcome unknown and not retried; link closed', 'Bluetooth operation timed out'],
    ['native Bluetooth is not supported on this operating system', 'Native Bluetooth unsupported'],
  ];
  for (const [error, title] of cases) assert.equal(bleProblem(error)?.title, title, error);
  assert.equal(bleProblem(undefined), undefined);
  assert.equal(bleProblem(''), undefined);
  assert.equal(bleProblem('serial port busy'), undefined);
});

test('isStale matches the three refusals that ask for a fresh read', () => {
  // internal/session/meshtastic_settings.go: expected value, revision and identity checks; nothing was written.
  for (const e of [
    'hop_limit changed since it was read; refresh before editing',
    'settings changed or radio reconnected; refresh before editing',
    'radio identity changed; refresh before editing',
  ])
    assert.equal(isStale(e), true, e);
  assert.equal(isStale('hop_limit must be 1–7'), false);
});

test('writeOutcome: unverified before stale before needs-key; anything else is refused', () => {
  assert.equal(writeOutcome('written, unverified: readback failed: link closed'), 'unverified');
  assert.equal(
    writeOutcome(
      'written, unverified: radio rebooting/unreachable (timeout); read the settings after the radio reconnects and do not retry blindly',
    ),
    'unverified',
  );
  assert.equal(writeOutcome('settings changed or radio reconnected; refresh before editing'), 'stale');
  assert.equal(
    writeOutcome(
      'enabling this channel with its stored key would use the publicly known default key #1; set an explicit settings.psk (allowSecrets)',
    ),
    'needs-key',
  );
  assert.equal(writeOutcome('hop_limit must be 1–7'), 'refused');
  assert.equal(writeOutcome('expected current value of hop_limit required'), 'refused');
});

test('errorField finds the field a server message starts with, preferring the longest path', () => {
  const paths = ['settings.psk', 'settings.name', 'hop_limit', 'hop'];
  assert.equal(errorField('hop_limit must be 1–7', paths), 'hop_limit');
  assert.equal(errorField('settings.psk must be exactly 0, 1, 16, 32 bytes (got 3)', paths), 'settings.psk');
  assert.equal(errorField('hop_limit: whole numbers only', paths), 'hop_limit');
  assert.equal(errorField('hop_limit changed since it was read; refresh before editing', paths), 'hop_limit');
  assert.equal(errorField('settings changed or radio reconnected; refresh before editing', paths), undefined);
  assert.equal(errorField('expected current value of hop_limit required', paths), undefined);
  assert.equal(errorField('hop_limits must be set', paths), undefined);
});

test('plainRefusal words the two refusals that name raw fields and keeps every other text', () => {
  const public1 =
    'enabling this channel with its stored key would use the publicly known default key #1; set an explicit settings.psk (allowSecrets)';
  const none =
    'enabling this channel with its stored key would make it unencrypted (one-byte key 0); set an explicit settings.psk (allowSecrets)';
  assert.match(plainRefusal(public1), /publicly known default key\. Set a key of your own/);
  assert.match(plainRefusal(none), /leave it unencrypted\. Set a key of your own/);
  for (const e of [public1, none]) assert.ok(!/settings\.psk|allowSecrets/.test(plainRefusal(e)), e);
  assert.match(
    plainRefusal('hop_limit changed since it was read; refresh before editing'),
    /changed on the radio after you read it/,
  );
  assert.ok(
    !plainRefusal('settings changed or radio reconnected; refresh before editing').includes('refresh before editing'),
  );
  assert.equal(plainRefusal('radio identity changed'), 'radio identity changed');
});

// Texts of internal/protocol/meshcore, verbatim.
test('coreOutcome: after a MeshCore write may have been sent, only a refusal by the radio reads as not applied', () => {
  for (const e of [
    'RF readback mismatch; reconnect and verify',
    'tuning readback mismatch; refresh before retry',
    'name readback mismatch',
    'channel readback mismatch; verify radio settings',
    'write accepted but readback failed; verify before retry',
    'channel outcome uncertain; reconnect and verify',
    'operation outcome uncertain; reconnect and verify',
    'device operation interrupted; verify before retry',
    'operation interrupted; refresh before retrying',
    'channel operation interrupted; read settings before retrying',
    'MeshCore response timeout; reconnect to avoid mismatched replies',
    'MeshCore session closed',
    'modem settings changed unexpectedly; reconnect and verify',
    'unexpected MeshCore response code 5; reconnect',
    'invalid tuning parameters response',
    'invalid custom variables encoding',
    'invalid allowed repeat frequency range',
    'radio identity changed; reconnect',
    'io: read/write on closed pipe',
    'unexpected EOF',
    'something new',
  ])
    assert.equal(coreOutcome(e), 'unverified', e);
  for (const e of [
    'radio rejected RF change',
    'radio rejected tuning change (illegal argument)',
    'radio busy; try again',
    'MeshCore not synchronized',
    'explicit confirmation required',
    'invalid or unconfirmed device change',
    'invalid name edit',
    'ambiguous RF edit',
    'RF settings unchanged',
    'edit modem and power separately',
    'unsupported band or cross-band change',
    'power exceeds conservative client or reported device bounds',
    'advertised coordinates outside geographic bounds',
    'current frequency is not an allowed client repeat frequency',
    'client repeat is on and the new frequency is not an allowed repeat frequency; turn client repeat off first',
    'value is not exactly representable by firmware; choose an adjacent value',
    'custom variable not reported by firmware',
    'device policy requires companion protocol v4+',
    'nonzero 16-byte channel secret required (32 hex characters)',
    'deletion requires empty name and key; primary channel deletion prohibited',
    'audit receipt could not be recorded, so nothing was sent to the radio: disk full',
  ])
    assert.equal(coreOutcome(e), 'refused', e);
  for (const e of [
    'channel changed or session restarted; refresh before editing',
    'device identity or name changed; refresh before editing',
    'RF settings changed; refresh before editing',
  ])
    assert.equal(coreOutcome(e), 'stale', e);
});

test('plainCoreRefusal words the refusals a person can act on', () => {
  assert.match(plainCoreRefusal('unsupported band or cross-band change'), /must stay within 433\.05–434\.79/);
  assert.match(plainCoreRefusal('current frequency is not an allowed client repeat frequency'), /Repeat options lists/);
  assert.match(
    plainCoreRefusal(
      'client repeat is on and the new frequency is not an allowed repeat frequency; turn client repeat off first',
    ),
    /Switch repeating off first/,
  );
  assert.match(plainCoreRefusal('tuning parameters changed; refresh before editing'), /changed on the radio/);
  assert.equal(plainCoreRefusal('radio rejected name change'), 'radio rejected name change');
});
