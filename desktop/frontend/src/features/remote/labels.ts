// Words for what a remote MeshCore node reports and accepts. The backend decides what may be read or changed
// (internal/protocol/meshcore/remote.go); its names are the firmware's command names, which mean little to a person.
export type RemoteLabel = { label: string; help: string; unit?: string; options?: Record<string, string> };

const onOff = { on: 'On', off: 'Off' };
export const remoteLabels: Record<string, RemoteLabel> = {
  name: { label: 'Name', help: 'The name other people see for this node.' },
  'advert.interval': {
    label: 'Advert interval, nearby',
    help: 'How often the node announces itself to its direct neighbours. 0 switches these adverts off.',
    unit: 'min',
  },
  'flood.advert.interval': {
    label: 'Advert interval, whole mesh',
    help: 'How often the node announces itself across the whole mesh. 0 switches these adverts off.',
    unit: 'h',
  },
  'advert.loc': {
    label: 'Location in adverts',
    help: 'Which position the node puts into its adverts. Everyone who hears an advert can see it.',
    options: { none: 'No location', share: 'Current location', prefs: 'Stored location' },
  },
  repeat: {
    label: 'Repeat traffic',
    help: 'Passes on the packets the node hears for others. A repeater that does not repeat no longer extends the mesh.',
    options: onOff,
  },
  'allow.read.only': {
    label: 'Allow reading without a password',
    help: 'Lets people who log in without a password read the room.',
    options: onOff,
  },
  'flood.max': {
    label: 'Hop limit',
    help: 'Packets that travelled further than this are not passed on.',
    unit: 'hops',
  },
  'flood.max.advert': {
    label: 'Hop limit for adverts',
    help: 'Adverts that travelled further than this are not passed on.',
    unit: 'hops',
  },
  'flood.max.unscoped': {
    label: 'Hop limit outside regions',
    help: 'The limit for packets that are not addressed to a region.',
    unit: 'hops',
  },
  'owner.info': { label: 'Owner information', help: 'A public text about who runs this node and how to reach them.' },
  'loop.detect': {
    label: 'Loop detection',
    help: 'How strictly the node drops packets that seem to go round in circles.',
    options: { off: 'Off', minimal: 'Minimal', moderate: 'Moderate', strict: 'Strict' },
  },
  af: {
    label: 'Airtime factor',
    help: 'After sending, the node stays silent for the time it was sending multiplied by this number.',
  },
  rxdelay: {
    label: 'Receive delay base',
    help: 'Makes the node wait before it handles packets with a weak signal. 0 switches the delay off.',
  },
  txdelay: {
    label: 'Send delay, whole mesh',
    help: 'A random pause before passing on packets meant for the whole mesh. Higher values avoid collisions.',
  },
  'direct.txdelay': {
    label: 'Send delay, known routes',
    help: 'A random pause before passing on packets that follow a known route.',
  },
  'agc.reset.interval': {
    label: 'Receiver reset interval',
    help: 'How often the node resets its receiver gain, which helps radios that go deaf near strong signals. 0 is off.',
    unit: 's',
  },
  'path.hash.mode': {
    label: 'Path ID size',
    help: 'How long the IDs in packet routes are: 0 is 1 byte, 1 is 2 bytes, 2 is 3 bytes.',
  },
  cad: {
    label: 'Listen before sending',
    help: 'Checks that the channel is free before the node sends.',
    options: onOff,
  },
  role: { label: 'Role', help: 'What this node does in the mesh.' },
  'public.key': { label: 'Public key', help: 'Identifies the node.' },
  lat: { label: 'Latitude', help: 'The stored position of the node.', unit: '°' },
  lon: { label: 'Longitude', help: 'The stored position of the node.', unit: '°' },
  radio: {
    label: 'Radio settings',
    help: 'Frequency, bandwidth and spreading factor must match the rest of the mesh. Used after a restart.',
  },
  freq: { label: 'Frequency', help: 'The frequency in use.', unit: 'MHz' },
  tx: { label: 'Transmit power', help: 'How strongly the node sends.', unit: 'dBm' },
  dutycycle: { label: 'Duty cycle', help: 'The largest share of time the node may send.' },
  ver: { label: 'Firmware version', help: 'The firmware the node runs.' },
  board: { label: 'Board', help: 'The hardware of the node.' },
  clock: { label: 'Clock', help: 'The time the node believes it is.' },
  power: { label: 'Power supply', help: 'What the node reports about its power supply.' },
  neighbors: { label: 'Neighbours', help: 'The repeaters this node hears directly.' },
};
export const remoteLabel = (name: string): RemoteLabel => remoteLabels[name] ?? { label: name, help: '' };

const reasons: Record<string, string> = {
  'login required': 'Log in to use this node.',
  'companion protocol version not validated':
    'MeshBridge has not been checked with this radio’s firmware, so it does not administer other nodes with it.',
  'unknown advertised node type': 'MeshBridge does not know this kind of node.',
  'chat nodes do not accept administration logins': 'This is a person’s radio. It does not accept administration.',
  'legacy login reply; remote CLI disabled':
    'The firmware of this node is too old for MeshBridge to change its settings.',
  'remote firmware level newer than the pin; remote CLI disabled':
    'The firmware of this node is newer than the versions MeshBridge has been checked with, so its settings are left alone.',
  'remote CLI requires an admin login': 'Settings need the admin password. You are logged in with fewer rights.',
  'sensor firmware does not answer status requests': 'Sensors do not answer status requests.',
};
/** Why something is unavailable, from RemoteCapabilities.Reason. */
export const plainReason = (reason: string) => reasons[reason] ?? reason;

export const accessLabels: Record<string, string> = {
  guest: 'guest',
  'read-only': 'read only',
  'read-write': 'read and write',
  admin: 'admin',
  unknown: 'unknown rights (old firmware)',
};
