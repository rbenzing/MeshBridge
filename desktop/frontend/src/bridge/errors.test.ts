// Characterisation tests with the exact server texts (internal/session, internal/protocol, internal/transport).
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  observationProblem,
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
  connectionProblem,
  remoteTimeoutSeconds,
  messageProblem,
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

test('connectionProblem explains every way a connection is refused', () => {
  const cases: [string, RegExp][] = [
    ['endpoint already reserved by radio base', /Another radio/], // internal/radios/hub.go reserve
    ['Access is denied.', /in use/], // Windows, port held by another program
    ['The system cannot find the file specified.', /not plugged in/], // Windows, port gone
    ['serial device disconnected: the USB cable was unplugged or the radio lost power', /USB connection ended/],
    ['expected COM port name', /not a USB port/],
    [
      'dial tcp 192.0.2.7:4403: connectex: No connection could be made because the target machine actively refused it.',
      /refused/,
    ],
    ['dial tcp 192.0.2.7:4403: connect: connection refused', /refused/],
    ['dial tcp: lookup radio.local: no such host', /not found/],
    ['dial tcp 192.0.2.7:4403: i/o timeout', /did not answer/],
    [
      'dial tcp 192.0.2.7:4403: connectex: A connection attempt failed because the connected party did not properly respond after a period of time, or established connection failed because connected host has failed to respond.',
      /did not answer/,
    ],
    ['dial tcp 192.0.2.7:4403: connectex: A socket operation was attempted to an unreachable host.', /did not answer/],
    ['simulated radio unreachable (rebooting or down)', /simulated radio/],
    ['simulated radio already connected', /simulated radio/],
    ['Bluetooth address must be six hex octets, e.g. 01:23:45:67:89:AB', /not a Bluetooth address/],
    ['radio session limit reached', /no room/],
    ['profile limit reached', /no room/],
    ['radio ID already exists', /taken/],
    // Bluetooth texts keep their own explanation.
    ['Bluetooth link lost', /link lost/],
  ];
  for (const [error, title] of cases) {
    const p = connectionProblem(error);
    assert.match(p.title, title, error);
    assert.equal(p.detail, undefined, error);
  }
});

test('connectionProblem keeps the text of an error it does not know', () => {
  const p = connectionProblem('GetCommState: The parameter is incorrect.');
  assert.equal(p.detail, 'GetCommState: The parameter is incorrect.');
  assert.ok(!p.title.includes('GetCommState') && !p.help.includes('GetCommState'));
});

test('messageProblem explains what happened to a message', () => {
  const saved = (cause: string) => `message saved as 0123; check history before resending: ${cause}`;
  const known: [string, RegExp][] = [
    [saved('unknown contact or ambiguous public-key prefix'), /does not know this contact/],
    [saved('network settings changed; message not sent'), /channels changed/],
    ['message not queued for this verified radio', /channels changed/],
    ['radio target changed; refresh', /channels changed/],
    ['network configuration unavailable; reconnect before saving an outbox draft', /not known yet/],
    ['history record limit reached; export and delete old messages', /history is full/],
    ['radio not synchronized for selected protocol', /not ready/],
    ['message in flight', /being sent/],
  ];
  for (const [error, title] of known) {
    const p = messageProblem(error);
    assert.match(p.title, title, error);
    assert.equal(p.detail, undefined, error);
  }
});

test('a message whose sending failed for an unknown reason may have been sent', () => {
  const error = 'message saved as 0123; check history before resending: write COM3: broken';
  const p = messageProblem(error);
  assert.match(p.title, /may not have been sent/);
  assert.equal(p.detail, error);
  assert.equal(messageProblem('odd').detail, 'odd');
});

test('a failed name request reads the same under a message and in the node details', () => {
  const known: [string, RegExp][] = [
    ['name request rate limit: wait 30 s between name requests on one radio', /wait a moment/],
    ['a name request is already running on this radio', /still running/],
    ['name request failed: DUTY_CYCLE_LIMIT', /sending time/],
    ['name request failed: MAX_RETRANSMIT', /not reached/],
    ['name request timed out without a reply (the node may be unreachable)', /not reached/],
  ];
  for (const explain of [messageProblem, observationProblem])
    for (const [error, title] of known) {
      const p = explain(error);
      assert.match(p.title, title, error);
      assert.equal(p.detail, undefined, error);
    }
});

test('observationProblem explains maps, traceroutes and exports', () => {
  const known: [string, RegExp][] = [
    ['maps: invalid PMTiles archive: bad magic', /not a map file/],
    ['maps: import source is not a regular file', /not a map file/],
    ['maps: unsupported PMTiles archive: tile type', /cannot be shown/],
    ['maps: store limit exceeded', /no room/],
    ['traceroute rate limit: wait 30 s between traceroutes on one radio', /wait a moment/],
    ['a traceroute is already running on this radio', /still running/],
    ['traceroute timed out without a reply (the node may be unreachable)', /Nobody answered/],
    ['no stored path to this repeater (it is reached by flood); nothing to trace', /cannot be traced/],
    ['MeshCore trace needs a repeater: only repeaters forward trace packets', /cannot be traced/],
    ['node must be a saved MeshCore contact (full public key)', /cannot be traced/],
    ['identity does not match the connected radio; refresh', /Another radio/],
    ['export exceeds 8 MiB; narrow the time window or choose one node', /too much for one file/],
  ];
  for (const [error, title] of known) {
    const p = observationProblem(error);
    assert.match(p.title, title, error);
    assert.equal(p.detail, undefined, error);
  }
  assert.equal(observationProblem('odd').detail, 'odd');
});
