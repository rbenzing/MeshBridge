// Classification of server error texts. The API returns plain messages, so these fragments must track the exact
// texts of internal/session, internal/protocol and internal/transport (tests use those texts verbatim).

/** A write whose reboot/readback did not complete: the change may or may not be applied. Never success. */
export const isUnverified = (error: string) => error.includes('written, unverified');
/** The request went out and nobody knows whether the radio, or the node behind it, acted on it. */
export const maybeDone = (error: string) => isUnverified(error) || error.includes('no response from remote node');
/** A channel enable refused because its stored key is public or empty; the user must supply a key. */
export const needsKey = (e: string) => e.includes('set an explicit settings.psk');
/** The radio's value, revision or identity changed since the read; nothing was written. Re-read, then rebase. */
export const isStale = (e: string) => e.includes('refresh before editing');

/** How a refused or failed settings write ended (05 §3.6). Unverified first: the radio may hold the change. */
export type WriteOutcome = 'unverified' | 'stale' | 'needs-key' | 'refused';
export function writeOutcome(e: string): WriteOutcome {
  return isUnverified(e) ? 'unverified' : isStale(e) ? 'stale' : needsKey(e) ? 'needs-key' : 'refused';
}

/**
 * A refusal in words for the person using the app. The server's texts name raw field paths ("settings.psk
 * (allowSecrets)", "hop_limit changed since it was read"); these two have a plain wording, any other text is kept.
 */
export function plainRefusal(e: string): string {
  if (needsKey(e))
    return `Enabling this channel with its stored key would ${e.includes('unencrypted') ? 'leave it unencrypted' : 'use the publicly known default key'}. Set a key of your own for this channel first.`;
  if (isStale(e))
    return 'A setting in this section changed on the radio after you read it. Read it again, then make your change.';
  return e;
}

/**
 * How a failed MeshCore settings write ended. Its client has no typed errors, so texts are matched, as the audit log
 * does (internal/radios/audit.go). Only a text that shows that nothing was changed reads as refused: anything not
 * recognised is "unverified", because the radio may hold the change.
 */
export function coreOutcome(e: string): WriteOutcome {
  const text = e.toLowerCase(),
    has = (parts: string[]) => parts.some((p) => text.includes(p));
  if (has(coreSent)) return 'unverified';
  if (isStale(e)) return 'stale';
  return has(coreRefused) ? 'refused' : 'unverified';
}
const coreSent = [
  'readback',
  'uncertain',
  'did not confirm',
  'and verify',
  'interrupted',
  'response',
  'timeout',
  'timed out',
  'closed',
  'broken pipe',
  'eof',
];
// Only texts of checks that run before sending. "invalid …" and "identity changed" alone are not among them: the
// read-back after a write can fail with those too.
const coreRefused = [
  'rejected',
  'nothing was sent',
  'not sent',
  'confirm',
  'not synchronized',
  'not connected',
  'busy',
  'blocked',
  'automatic reconnect',
  'require',
  'unsupported',
  'not supported',
  'name edit',
  'position edit',
  'must',
  'ambiguous',
  'undefined',
  'exceeds',
  'out of range',
  'outside',
  'unchanged',
  'separately',
  'not exactly representable',
  'not reported',
  'not an allowed',
  'prohibited',
];

/** MeshCore refusals in plain words; any other text is kept. */
export function plainCoreRefusal(e: string): string {
  if (e.includes('cross-band change'))
    return 'The new channel does not fit in the frequency band this radio uses. The whole channel, including its bandwidth, must stay within 433.05–434.79, 863–870 or 902–928 MHz, and the band itself cannot be changed here.';
  if (e.includes('current frequency is not an allowed client repeat frequency'))
    return 'The firmware does not allow repeating on the current frequency. Repeat options lists the frequencies it allows.';
  if (e.includes('client repeat is on and the new frequency'))
    return 'This radio repeats traffic for others, and the firmware does not allow that on the new frequency. Switch repeating off first.';
  if (e.includes('not exactly representable'))
    return 'The firmware cannot store one of these numbers exactly. Choose a slightly different one.';
  return plainRefusal(e);
}

/** The field a server message is about: Meshtastic messages start with its path ("hop_limit must be 1–7"). */
export function errorField(e: string, paths: readonly string[]): string | undefined {
  return [...paths].sort((a, b) => b.length - a.length).find((p) => e.startsWith(p) && /^[ :]/.test(e.slice(p.length)));
}

// Bridge long-route timeout is 160 s plus transport slack (docs/MESHCORE.md "Timeouts").
export const remoteTimeoutSeconds = 160;
/** Remote failures in plain words. Replies can time out; the outcome is then unknown and must never read as success. */
export function remoteError(error: string) {
  if (/no response from remote node|timed out|timeout|deadline/i.test(error))
    return 'The node did not answer in time. It may or may not have acted on the request, so read it again before you retry.';
  if (error.includes('remote node rejected the login')) return 'The node refused the login. Check the password.';
  if (isStale(error))
    return 'This setting changed on the node after you read it. Read it again, then make your change.';
  return error;
}

export type BleProblem = { title: string; help: string };
// Classifies the native BLE errors returned by internal/transport (gatt.go, ble_windows.go).
const bleProblems: [string[], BleProblem][] = [
  [
    ['pairing required'],
    {
      title: 'Pairing required',
      help: 'Pair the radio in Windows Settings › Bluetooth & devices and enter its PIN there, then connect again.',
    },
  ],
  [
    ['expected firmware GATT profile', 'GATT service not found', 'GATT characteristic not found'],
    {
      title: 'Firmware profile mismatch',
      help: 'The radio does not expose the selected firmware’s Bluetooth service. Check the firmware selection and that the radio runs Meshtastic or MeshCore companion firmware with Bluetooth enabled.',
    },
  ],
  [
    ['Bluetooth link lost'],
    {
      title: 'Bluetooth link lost',
      help: 'The radio disconnected or went out of range. Nothing is resent automatically; reconnect and check message delivery state.',
    },
  ],
  [
    ['exceeds the Bluetooth write bound', 'larger than the firmware frame bound'],
    {
      title: 'Payload too large',
      help: 'The data exceeds the Bluetooth frame limit. Shorten the message; oversized frames are refused rather than split.',
    },
  ],
  [
    ['adapter off or unavailable'],
    {
      title: 'Bluetooth adapter off or unavailable',
      help: 'Turn Bluetooth on in Windows Settings › Bluetooth & devices (or connect a Bluetooth adapter) and try again.',
    },
  ],
  [
    ['Bluetooth operation timed out'],
    {
      title: 'Bluetooth operation timed out',
      help: 'The outcome is unknown and was not retried; the link was closed. Reconnect before trying again.',
    },
  ],
  [
    ['not supported on this operating system'],
    {
      title: 'Native Bluetooth unsupported',
      help: 'Native Bluetooth is implemented for Windows only. Use USB / COM or TCP.',
    },
  ],
];
export function bleProblem(error?: string): BleProblem | undefined {
  if (!error) return;
  for (const [fragments, problem] of bleProblems) if (fragments.some((f) => error.includes(f))) return problem;
}

/** A failure in words, with the original text kept only when it was not recognised. */
export type Problem = { title: string; help: string; detail?: string };
// Errors of opening a connection: internal/radios/hub.go, internal/transport and what Windows says about ports and
// sockets. Bluetooth has its own list above.
const connectionProblems: [string[], Problem][] = [
  [
    ['endpoint already reserved by radio'],
    {
      title: 'Another radio uses this connection',
      help: 'Disconnect that radio first, or choose another connection.',
    },
  ],
  [
    ['Access is denied'],
    {
      title: 'The USB port is in use',
      help: 'Another program has it open, for example a serial monitor or a flashing tool. Close that program and try again.',
    },
  ],
  [
    ['cannot find the file specified', 'no such file or directory'],
    {
      title: 'The radio is not plugged in',
      help: 'Nothing is connected to this USB port. Plug the radio in and check the port: it can have another number now.',
    },
  ],
  [
    ['serial device disconnected'],
    { title: 'The USB connection ended', help: 'The cable was unplugged or the radio lost power.' },
  ],
  [
    ['expected COM port name', 'expected a serial device under /dev'],
    { title: 'This is not a USB port', help: 'Choose a port from the list. On Windows its name looks like COM5.' },
  ],
  [
    ['actively refused', 'connection refused'],
    {
      title: 'The radio refused the connection',
      help: 'Something answers at this address, but not on this port. Check the port and that network access is switched on in the radio.',
    },
  ],
  [
    ['no such host'],
    { title: 'This address was not found', help: 'Check the spelling, or use the IP address of the radio.' },
  ],
  [
    [
      'i/o timeout',
      'did not properly respond',
      'unreachable host',
      'unreachable network',
      'no route to host',
      'context deadline exceeded',
    ],
    {
      title: 'The radio did not answer',
      help: 'Check that it is switched on, in reach and, for a network connection, in the same network as this computer.',
    },
  ],
  [
    ['simulated radio'],
    {
      title: 'The simulated radio is not free',
      help: 'It is restarting, or another radio in the list uses it. Try again in a moment.',
    },
  ],
  [
    ['Bluetooth address must be'],
    { title: 'This is not a Bluetooth address', help: 'It looks like 01:23:45:67:89:AB. Search and choose the radio.' },
  ],
  [
    ['radio session limit reached'],
    { title: 'There is no room for another radio', help: 'MeshBridge keeps up to 16 radios. Remove one first.' },
  ],
  [
    ['profile limit reached'],
    { title: 'There is no room for another saved connection', help: 'Delete one that you no longer need.' },
  ],
  [['radio ID already exists'], { title: 'This name is taken', help: 'Give the radio another name.' }],
];
const problemIn = (list: [string[], Problem][], error: string) =>
  list.find(([parts]) => parts.some((p) => error.includes(p)))?.[1];
const unknownProblem = (error: string): Problem => ({
  title: 'That did not work',
  help: 'MeshBridge could not finish this. The technical details can help to find out why.',
  detail: error,
});
/** Why a radio could not be connected or saved. */
export const connectionProblem = (error: string): Problem =>
  bleProblem(error) ?? problemIn(connectionProblems, error) ?? unknownProblem(error);

// Errors of asking a node for its name and key: internal/session/userinfo.go and mesh_request.go.
const nameRequestProblems: [string[], Problem][] = [
  [
    ['name request rate limit'],
    { title: 'Please wait a moment', help: 'A radio may ask once every 30 seconds. Nothing was sent.' },
  ],
  [
    ['name request is already running'],
    { title: 'A request is still running', help: 'Wait for its answer before you send the next one.' },
  ],
  [
    ['name request failed: DUTY_CYCLE_LIMIT'],
    { title: 'The radio has used up its sending time', help: 'The rules of your region limit it. Try again later.' },
  ],
  [
    ['name request failed', 'name request timed out'],
    { title: 'The node was not reached', help: 'It may be switched off or out of reach. Try again later.' },
  ],
];

// Errors of sending, releasing and deleting messages: internal/radios/history.go, internal/chat/store.go and the
// clients of both firmwares.
const messageProblems: [string[], Problem][] = [
  ...nameRequestProblems,
  [
    ['unknown contact or ambiguous public-key prefix'],
    {
      title: 'The radio does not know this contact',
      help: 'Nothing was sent. Add the person under Nodes & map › Contacts, then send the message again.',
    },
  ],
  [
    [
      'network settings changed',
      'network not verified',
      'not queued for this verified radio',
      'radio identity changed',
      'radio target changed',
    ],
    {
      title: 'The radio or its channels changed',
      help: 'Nothing was sent, because the message was meant for the settings before. Check the recipient, then send the text again.',
    },
  ],
  [
    ['network configuration unavailable'],
    {
      title: 'The channels of this radio are not known yet',
      help: 'Connect the radio once, so that MeshBridge can read them. Then a message can wait in the outbox.',
    },
  ],
  [
    ['history storage limit', 'history record limit', 'history deletion limit'],
    { title: 'The message history is full', help: 'Export the messages you want to keep, then delete old ones.' },
  ],
  [
    ['invalid or oversized'],
    { title: 'The message is too long', help: 'Nothing was sent. Shorten the text and try again.' },
  ],
  [
    ['radio rejected message'],
    { title: 'The radio refused the message', help: 'It is kept in the conversation. Nothing was sent over the air.' },
  ],
  [
    ['message in flight'],
    { title: 'This message is being sent', help: 'It can be deleted when the radio has answered.' },
  ],
  [
    ['not synchronized', 'MeshCore not connected'],
    { title: 'The radio is not ready', help: 'Nothing was sent. Wait until it is connected and try again.' },
  ],
];
/** Why a message was not sent, saved or deleted. One that may have been sent never reads as "not sent". */
export function messageProblem(error: string): Problem {
  return (
    problemIn(messageProblems, error) ??
    (error.includes('check history before resending')
      ? {
          title: 'The message may not have been sent',
          help: 'It is kept in the conversation. Check whether it arrived before you send it again.',
          detail: error,
        }
      : unknownProblem(error))
  );
}

// Errors of the map, traceroute, export and stored observations: internal/observe, internal/maps and
// internal/session/observe.go.
const observationProblems: [string[], Problem][] = [
  ...nameRequestProblems,
  [
    ['invalid PMTiles archive', 'not a regular file'],
    { title: 'This is not a map file', help: 'MeshBridge reads offline maps in the PMTiles format (.pmtiles).' },
  ],
  [
    ['unsupported PMTiles archive'],
    {
      title: 'This map file cannot be shown',
      help: 'It is a PMTiles file, but of a kind MeshBridge cannot draw. Try another map.',
    },
  ],
  [
    ['maps: store limit exceeded'],
    { title: 'There is no room for this map', help: 'Delete a map you no longer need, or use a smaller one.' },
  ],
  [
    ['traceroute rate limit'],
    { title: 'Please wait a moment', help: 'A radio may send one traceroute every 30 seconds. Nothing was sent.' },
  ],
  [
    ['traceroute is already running'],
    { title: 'A traceroute is still running', help: 'Wait for its answer before you send the next one.' },
  ],
  [
    ['traceroute timed out'],
    {
      title: 'Nobody answered the traceroute',
      help: 'The node may be out of reach or switched off. It can also answer without the reply reaching this radio.',
    },
  ],
  [
    ['no stored path to this repeater', 'only repeaters forward trace packets', 'must be a saved MeshCore contact'],
    {
      title: 'This node cannot be traced',
      help: 'MeshCore traces only saved repeaters the radio knows a route to. Nothing was sent.',
    },
  ],
  [
    ['identity does not match the connected radio'],
    { title: 'Another radio is connected now', help: 'Nothing was sent. Look at the nodes again, then retry.' },
  ],
  [['export exceeds'], { title: 'This is too much for one file', help: 'Choose a shorter time range.' }],
];
/** Why a map, a traceroute, an export or a deletion did not work. */
export const observationProblem = (error: string): Problem =>
  problemIn(observationProblems, error) ?? unknownProblem(error);
