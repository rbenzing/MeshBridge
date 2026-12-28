// Rules of the connection form and of saved connections (docs/ux/03 §4.10). The backend checks everything again
// (internal/radios/hub.go validate); these rules keep the form from offering what it always refuses.
import { nativeBLE, type Profile, type Protocol, type Radio, type Spec } from '../../bridge/types.ts';

export type ConnectionKind = 'serial' | typeof nativeBLE | 'tcp' | 'simulator';
export type Connection = {
  kind: ConnectionKind;
  address: string;
  baud: number;
  protocol: Protocol;
  auto: boolean;
};

export const kinds: { value: ConnectionKind; label: string }[] = [
  { value: 'serial', label: 'USB' },
  { value: nativeBLE, label: 'Bluetooth' },
  { value: 'tcp', label: 'Network' },
  { value: 'simulator', label: 'Simulator' },
];
export const baudRates = [9600, 19200, 38400, 57600, 115200, 230400];
const defaultBaud = 115200,
  /** The port a Meshtastic radio listens on. */
  defaultPort = 4403;

export const newConnection = (): Connection => ({
  kind: 'serial',
  address: '',
  baud: defaultBaud,
  protocol: 'meshtastic',
  auto: true,
});

/** The form for a radio or a saved connection; one that was never connected starts as a new connection. */
export function connectionOf(spec: Spec | undefined, auto: boolean): Connection {
  const kind = kinds.find((k) => k.value === spec?.kind)?.value;
  if (!spec || !kind) return newConnection();
  return { kind, address: spec.address, baud: spec.baud || defaultBaud, protocol: spec.protocol || 'raw', auto };
}

/** Which firmware can be reached this way: Bluetooth has no raw console, and MeshCore does not listen on the network. */
export function firmwareChoices(kind: ConnectionKind): { value: Protocol; label: string }[] {
  const all: { value: Protocol; label: string }[] = [
    { value: 'meshtastic', label: 'Meshtastic' },
    { value: 'meshcore', label: 'MeshCore' },
    { value: 'raw', label: 'Other (raw console only)' },
  ];
  return all.filter((f) => !(f.value === 'raw' && kind === nativeBLE) && !(f.value === 'meshcore' && kind === 'tcp'));
}

/** Another kind of connection has another kind of address; the firmware stays when it can. */
export function withKind(c: Connection, kind: ConnectionKind): Connection {
  if (kind === c.kind) return c;
  const offered = firmwareChoices(kind).some((f) => f.value === c.protocol);
  return { ...c, kind, address: '', baud: defaultBaud, protocol: offered ? c.protocol : 'meshtastic' };
}

/** "192.0.2.7" and "radio.local" get the usual port; an address with a port, also "[::1]:4403", is kept. */
export function networkAddress(text: string): string {
  const a = text.trim();
  if (!a || /^\[[^\]]*\]:/.test(a)) return a;
  if (a.startsWith('[')) return `${a}:${defaultPort}`;
  const colons = a.split(':').length - 1;
  if (colons > 1) return `[${a}]:${defaultPort}`; // an IPv6 address without brackets
  return colons ? a : `${a}:${defaultPort}`;
}

/** What is missing or wrong in the address; undefined when it can be used. */
export function addressProblem(c: Connection): string | undefined {
  const a = c.address.trim();
  switch (c.kind) {
    case 'serial':
      return a ? undefined : 'Choose the USB port of your radio.';
    case nativeBLE:
      if (!a) return 'Search for your radio and choose it.';
      return /^([0-9a-f]{2}[:-]?){5}[0-9a-f]{2}$/i.test(a)
        ? undefined
        : 'A Bluetooth address looks like 01:23:45:67:89:AB.';
    case 'tcp': {
      if (!a) return 'Enter the address of your radio.';
      const [, host, port] = /^(.*):([^:\]]*)$/.exec(networkAddress(a)) ?? [];
      if (!host || /\s/.test(host)) return 'Enter a host name or an IP address.';
      return /^\d{1,5}$/.test(port) && Number(port) >= 1 && Number(port) <= 65535
        ? undefined
        : 'The port must be a number from 1 to 65535.';
    }
    case 'simulator':
      return undefined;
  }
}

/**
 * `radio` is the name in the list. A simulated radio without a name of its own takes it: a nameless one would come back
 * from a restart as another radio, and no change that restarts it could be verified.
 */
export function toSpec(c: Connection, radio: string): Spec {
  const typed = c.address.trim(),
    address = c.kind === 'tcp' ? networkAddress(typed) : c.kind === 'simulator' ? typed || radio : typed;
  return { kind: c.kind, address, baud: c.baud, protocol: c.protocol };
}

/** Radios and saved connections share one rule for names (internal/radios/hub.go idPattern). */
export function nameProblem(name: string, taken: readonly string[]): string | undefined {
  if (!name) return 'Enter a name.';
  if (!/^[A-Za-z0-9_-]{1,40}$/.test(name)) return 'Use up to 40 letters, digits, - and _, without spaces.';
  return taken.includes(name) ? 'Another radio has this name.' : undefined;
}
export function suggestName(taken: readonly string[]): string {
  let n = 2;
  while (taken.includes(`radio-${n}`)) n++;
  return `radio-${n}`;
}

/**
 * What "Connect" on a saved connection does (docs/ux/07 §10 D5): the radio with its name is used again, or added when
 * there is none. One that is connected, or trying to be, is only selected.
 */
export function connectPlan(saved: Profile, radios: readonly Radio[]): 'select' | 'connect' | 'add' {
  const radio = radios.find((r) => r.id === saved.name);
  if (!radio) return 'add';
  return radio.connected || radio.retrying ? 'select' : 'connect';
}

/** Signal strength in words beside the number, which few people can judge. */
export const signalText = (rssi: number) =>
  `${rssi >= -70 ? 'Strong' : rssi >= -85 ? 'Fair' : 'Weak'} signal (${rssi} dBm)`;

/** "COM5 · Silicon Labs CP210x USB to UART Bridge": Windows repeats the port inside the name. */
export function portLabel(p: { address: string; name: string }): string {
  const name = p.name.replace(`(${p.address})`, '').trim();
  return name && name !== p.address ? `${p.address} · ${name}` : p.address;
}
