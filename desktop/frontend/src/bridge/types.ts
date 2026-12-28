// Shapes of the bridge routes' JSON (internal/application/bridge.go and the session/radio packages), plus the protocol
// enumerations the UI shows. Moved unchanged from src/api.ts (docs/ux/07-implementation-plan.md §2, step S1).
export type Protocol = 'raw' | 'meshtastic' | 'meshcore';
export type Spec = { kind: string; address: string; baud: number; protocol: Protocol };
export type Radio = {
  id: string;
  spec: Spec;
  connected: boolean;
  ready: boolean;
  /** The radio is in power-saving sleep and has not answered yet; the backend keeps asking. */
  asleep?: boolean;
  auto: boolean;
  retrying: boolean;
  lastError?: string;
};
export type Profile = { name: string; spec: Spec; auto: boolean };
export type Port = { address: string; name: string; vid?: string; pid?: string };
export type Log = { seq: number; time: string; kind: string; text: string; hex?: string };
export type Metrics = { battery?: number; voltage?: number; channelUtil?: number; airUtil?: number; uptime?: number };
export type Node = {
  id: number;
  name: string;
  short: string;
  lat?: number;
  lon?: number;
  snr?: number;
  metrics?: Metrics;
};
export type MeshMessage = {
  from: number;
  to: number;
  channel: number;
  status: string;
  text: string;
  outgoing: boolean;
};
export type Contact = { key: string; name: string; role: number; lat?: number; lon?: number };
export type CoreMessage = {
  peer?: string;
  channel?: number;
  status: string;
  text: string;
  outgoing: boolean;
  snr?: number;
};
export type DevicePolicy = { multiAck: number; location: number; telemetry: number; manualContacts: number };
export type Core = {
  connected: boolean;
  ready: boolean;
  error?: string;
  historyError?: string;
  device: { model: string; firmware: string; maxChannels: number; version: number };
  self: { key: string; name: string; frequency: number; sf: number; maxPower: number; policy: DevicePolicy };
  contacts: Contact[];
  messages: CoreMessage[];
  batteryMV: number;
};
export type ChannelInfo = {
  index: number;
  name: string;
  role: number;
  keyMode: string;
  uplink: boolean;
  downlink: boolean;
};
export type CoreChannel = { index: number; name: string; keyConfigured: boolean; revision: string };
export type DisplayInfo = {
  screenOnSeconds: number;
  carouselSeconds: number;
  flip: boolean;
  units: number;
  oled: number;
  mode: number;
  bold: boolean;
  wakeOnMotion: boolean;
};
export type AdvertPosition = { latE6: number; lonE6: number };
export type RFSettings = { frequencyKHz: number; bandwidthHz: number; sf: number; cr: number; power: number };
export type DeviceSettings = { self: Core['self']; clock: number; position: AdvertPosition; rf: RFSettings };
export type ContactAdmin = {
  identity: string;
  pending: { contact: Contact; revision: string }[] | null;
  saved: Contact[] | null;
};
export type RestorePreview = {
  current: unknown;
  desired: unknown;
  sections: string[];
  revision: string;
  applied?: string;
  channelKeyChanged?: boolean;
  changedKeySlots?: number[];
};
export type State = {
  connected: boolean;
  spec: Spec;
  events: Log[];
  cursor: number;
  ready: boolean;
  local: number;
  nodes: Node[];
  messages: MeshMessage[];
  configRecords: number;
  display?: DisplayInfo;
  channels: ChannelInfo[];
  configSections: { kind: string; field: number }[];
  meshcore?: Core;
  historyError?: string;
};
export type Target = { protocol?: Protocol; identity?: string; kind?: string; address?: string; network?: string };
export type RecordItem = {
  id: string;
  target: Target;
  text: string;
  conversation: string;
  /** The channel it was sent over; null for a MeshCore direct message. */
  channel?: number | null;
  sender?: string;
  outgoing: boolean;
  status: string;
  created: string;
  unread: boolean;
};
export type UnreadSummary = { total: number; byRadio: Record<string, number>; arrivals: number };
export type History = {
  target: Target;
  ready: boolean;
  records: RecordItem[];
  next: number;
  unread: number;
  conversations: string[];
};
/** history/conversations (internal/chat/summary.go), the conversation with the newest message first. */
export type ConversationSummary = { conversation: string; unread: number; queued: number; last: RecordItem };
export type ConversationList = {
  target: Target;
  ready: boolean;
  conversations: ConversationSummary[];
  /** What the filter "current target only" leaves out. */
  hidden: { messages: number; unread: number };
};
export type ExportKind =
  | 'console'
  | 'history'
  | 'settings'
  | 'settings-backup'
  | 'meshcore-advert'
  | 'observe-geojson'
  | 'observe-kml'
  | 'observe-csv';

// MeshCore local and remote administration (docs/MESHCORE.md).
export type CoreCapabilities = {
  version: number;
  known: boolean;
  advert: boolean;
  contacts: boolean;
  tuning: boolean;
  customVars: boolean;
  advertPath: boolean;
  storage: boolean;
  telemetryEnv: boolean;
  stats: boolean;
  autoAdd: boolean;
  autoAddMaxHops: boolean;
  repeatFrequencies: boolean;
  clientRepeat: boolean;
  pathHashMode: boolean;
  remoteLogin: boolean;
  remoteStatus: boolean;
  remoteTelemetry: boolean;
  remoteCli: boolean;
  selfTelemetry?: boolean;
};
export type CoreTuning = { rxDelayBaseMilli: number; airtimeFactorMilli: number };
export type AutoAdd = { flags: number; maxHops?: number };
export type CustomVar = { name: string; value: string };
export type RadioOptions = {
  clientRepeat?: boolean;
  pathHashMode?: number;
  repeatFrequencies: { lowerKHz: number; upperKHz: number }[] | null;
};
export type Diagnostics = {
  batteryMV: number;
  storageUsedKB?: number;
  storageTotalKB?: number;
  core?: { batteryMV: number; uptimeSecs: number; errFlags: number; queueLen: number };
  radio?: { noiseFloor: number; lastRssi: number; lastSnr: number; txAirSecs: number; rxAirSecs: number };
  packets?: Record<string, number>;
};
export type ContactDetail = { contact: Contact; advertPath?: { receivedAt: number; pathLen: number; path: string } };
export type RemoteSession = {
  key: string;
  name: string;
  role: string;
  admin: boolean;
  accessLevel: string;
  permissions?: number;
  firmwareLevel?: number;
  serverTime?: number;
  legacy: boolean;
  loggedInAt: number;
};
export type RemoteCapabilities = {
  key: string;
  role: string;
  login: boolean;
  status: boolean;
  telemetry: boolean;
  cli: boolean;
  logout: boolean;
  reason?: string;
  session?: RemoteSession;
};
export type RemoteSetting = {
  name: string;
  roles: string[];
  writable: boolean;
  kind: string;
  options?: string[];
  min?: number;
  max?: number;
  step?: number;
  zeroAllowed?: boolean;
  strandRisk?: boolean;
  pending?: string;
};
export type RemoteValue = { key: string; name: string; value: string; pending?: string };
export type PasswordKind = 'admin' | 'guest' | 'read-only';
export type RemoteTelemetry = {
  records: { channel: number; type: number; name: string; values: number[] }[] | null;
  undecoded: number;
};
export const contactRoles: Record<number, string> = { 1: 'chat', 2: 'repeater', 3: 'room server', 4: 'sensor' };
/** Remote administration targets: repeaters and room servers (and sensors, which accept login and telemetry). */
export const remoteRoles = [2, 3, 4];

// Meshtastic settings administration (docs/DEVICE-SETTINGS.md 0.6.21, docs/CHANNELS.md).
export type MtAccess = 'editable' | 'read-only' | 'unsupported';
export type MtFirmware = {
  section: string;
  rebootWithoutTransaction: string;
  rebootFields?: string[];
  bluetoothDropOnSet?: boolean;
  rebootOnCommit: boolean;
};
export type MtOption = { name: string; number: number; deprecated?: boolean; allowed: boolean };
/** FieldMeta (internal/protocol/meshtastic/metadata.go). */
export type MtFieldMeta = {
  path: string;
  type: string;
  access: MtAccess;
  secret?: boolean;
  note?: string;
  options?: MtOption[];
  min?: number;
  max?: number;
  zeroDefault?: boolean;
  extra?: number[];
  /** When set, the only accepted integers. */
  values?: number[];
  /** An editable repeated field of at most maxItems elements (unique: no duplicates). */
  maxItems?: number;
  unique?: boolean;
  minBytes?: number;
  maxBytes?: number;
  lengths?: number[];
  printableAscii?: boolean;
  notBlank?: boolean;
};
/** SectionInfo (internal/protocol/meshtastic/settings.go); fields is null for sections without field metadata. */
export type MtSectionInfo = {
  id: string;
  access: MtAccess;
  note?: string;
  firmware?: MtFirmware;
  fields: MtFieldMeta[] | null;
};
/** FieldMeta plus the read value. */
export type MtField = MtFieldMeta & { redacted?: boolean; set?: boolean; value: unknown };
export type MtSection = {
  local: number;
  revision: string;
  section: string;
  fields: MtField[];
  unknownFields: boolean;
  firmware?: MtFirmware;
};
export type MtPlan = {
  section: string;
  strategy: 'direct' | 'transaction';
  reboot: boolean;
  rebootFields?: string[];
  bluetoothDropOnSet?: boolean;
  reason: string;
  requiresConfirmReboot: boolean;
  autoReconnect: boolean;
};
export type MtResult = {
  section: string;
  status: string;
  rebooted: boolean;
  plan: MtPlan;
  before: MtSection;
  after: MtSection;
};
export type MtRestoreSection = {
  section: string;
  changes: { path: string; current: unknown; desired: unknown }[] | null;
  secretChanges?: string[];
  skipped?: { path: string; reason: string }[];
  plan?: MtPlan;
};
export type MtRestorePreview = {
  local: number;
  model: string;
  firmware: string;
  secrets: boolean;
  revision: string;
  sections: MtRestoreSection[] | null;
  unsupported: MtSectionInfo[] | null;
  applied?: string;
  result?: MtResult;
};
export const channelRoles = ['Disabled', 'Primary', 'Secondary'];

/** Transport kind of the Go-native (OS) Bluetooth LE central. */
export const nativeBLE = 'ble-native';
export type BleScanResult = { address: string; name: string; rssi: number; protocol: Protocol };
export type BleScanStatus = {
  running: boolean;
  cancelled: boolean;
  truncated: boolean;
  error?: string;
  results: BleScanResult[] | null;
};
