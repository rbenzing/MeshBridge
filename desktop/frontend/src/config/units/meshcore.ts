// MeshCore write units (docs/ux/05-modes-onboarding-config.md §3.1). Each unit reads one companion route into the
// shape the settings panels use, and writes the smallest thing the backend verifies. Identity and expected values
// always come from the baseline read, so a value that changed meanwhile is refused instead of overwritten.
// Bounds and version rules mirror internal/protocol/meshcore; the server stays authoritative.
import type {
  AutoAdd,
  CoreCapabilities,
  CoreChannel,
  CoreTuning,
  CustomVar,
  DevicePolicy,
  DeviceSettings,
  RadioOptions,
  RFSettings,
} from '../../bridge/types.ts';
import { dirtyPaths, type Baseline, type Draft } from '../../state/drafts.ts';
import { PartlyApplied, type Request } from '../apply.ts';
import { clientErrors, type SettingField, type SettingsSection } from '../section.ts';

/** What the connected companion reported about itself. */
export type Companion = { identity: string; version: number };

const channelIndex = (section: string) => (section.startsWith('channel.') ? Number(section.slice(8)) : undefined);
type Values = Baseline['values'];

// --- Why a setting cannot be changed on this radio ---

const needs = (version: number, min: number) =>
  version >= min
    ? undefined
    : `Needs newer firmware: companion protocol ${min} or later. This radio has protocol ${version}.`;
/** Why a companion does not offer something; undefined when it does. Unchecked protocol versions are refused too. */
export const adminGate = (caps: CoreCapabilities, ok: boolean, min: number) =>
  !caps.known
    ? `MeshBridge has not been checked with this radio’s firmware (companion protocol ${caps.version}), so this is not available.`
    : ok
      ? undefined
      : needs(caps.version, min);
const unknownValues =
  'This radio reports a value MeshBridge does not know. The settings are left alone so nothing is lost.';

// --- Reading: route answers as sections ---

const field = (path: string, type: string, value: unknown, more: Partial<SettingField> = {}): SettingField => ({
  path,
  type,
  access: 'editable',
  value,
  ...more,
});
/** A choice between numbers, kept as text like every other choice; an unlisted value the radio holds stays visible. */
const choice = (path: string, value: number, numbers: number[], more: Partial<SettingField> = {}) =>
  field(path, 'enum', String(value), {
    options: [
      ...numbers.map((n) => ({ name: String(n), number: n, allowed: true })),
      ...(numbers.includes(value) ? [] : [{ name: String(value), number: value, allowed: false }]),
    ],
    ...more,
  });
const sectionOf = (
  section: string,
  local: string,
  fields: SettingField[],
  more: Partial<SettingsSection> = {},
): SettingsSection => ({ section, local, revision: '', fields, ...more });
const closed = (section: string, local: string, reason: string) =>
  sectionOf(section, local, [], { unavailable: reason });

const telemetryMode = (policy: DevicePolicy, shift: number) => (policy.telemetry >> shift) & 3;
function policyProblem(p: DevicePolicy, version: number) {
  if (version < 4) return needs(version, 4);
  const telemetryKnown = (p.telemetry & 0xc0) === 0 && [0, 2, 4].every((shift) => telemetryMode(p, shift) <= 2);
  const known =
    p.manualContacts <= 1 && (version < 5 || (p.location <= 1 && telemetryKnown)) && (version < 7 || p.multiAck <= 1);
  return known ? undefined : unknownValues;
}

/** The firmware accepts up to 22 dBm; a board may report less. */
const powerLimit = 22;

/** One part of the `meshcore/device` answer. */
export function deviceSection(section: string, v: DeviceSettings, version: number): SettingsSection {
  const of = (fields: SettingField[]) => sectionOf(section, v.self.key, fields);
  switch (section) {
    case 'name':
      return of([field('name', 'string', v.self.name, { minBytes: 1, maxBytes: 31 })]);
    case 'position':
      return of([
        field('lat', 'double', v.position.latE6 / 1e6, { min: -90, max: 90, step: 1e-6 }),
        field('lon', 'double', v.position.lonE6 / 1e6, { min: -180, max: 180, step: 1e-6 }),
      ]);
    case 'modem':
      return of([
        field('frequency', 'double', v.rf.frequencyKHz / 1000, { min: 433.05, max: 928, step: 0.001 }),
        choice('bandwidth', v.rf.bandwidthHz, [62500, 125000, 250000, 500000]),
        choice('sf', v.rf.sf, [7, 8, 9, 10, 11, 12]),
        choice('cr', v.rf.cr, [5, 6, 7, 8]),
      ]);
    case 'power':
      return of([field('power', 'int32', v.rf.power, { min: 0, max: Math.min(powerLimit, v.self.maxPower) })]);
    case 'policy': {
      const p = v.self.policy,
        problem = policyProblem(p, version);
      if (problem) return closed(section, v.self.key, problem);
      const v5 = { unavailable: needs(version, 5) };
      return of([
        field('manualContacts', 'bool', p.manualContacts === 1),
        field('location', 'bool', p.location === 1, v5),
        choice('telemetryBase', telemetryMode(p, 0), [0, 1, 2], v5),
        choice('telemetryLocation', telemetryMode(p, 2), [0, 1, 2], v5),
        field('multiAck', 'bool', p.multiAck === 1, { unavailable: needs(version, 7) }),
      ]);
    }
  }
  throw Error(`${section} is not a MeshCore settings section`);
}

/** Firmware flag bits of the automatic contact add (docs/MESHCORE-COMMANDS.md, command 58). */
const autoAddBits = { overwrite: 1, chat: 2, repeater: 4, room: 8, sensor: 16 };
const autoAddSection = (local: string, v: AutoAdd) =>
  v.flags & ~31
    ? closed('autoadd', local, unknownValues)
    : sectionOf('autoadd', local, [
        ...Object.entries(autoAddBits).map(([path, bit]) => field(path, 'bool', (v.flags & bit) !== 0)),
        ...(v.maxHops === undefined ? [] : [field('maxHops', 'uint32', v.maxHops, { min: 0, max: 64 })]),
      ]);

const tuningSection = (local: string, v: CoreTuning) =>
  sectionOf('tuning', local, [
    field('rxDelayBase', 'double', v.rxDelayBaseMilli / 1000, { min: 0, max: 20, step: 0.001 }),
    field('airtimeFactor', 'double', v.airtimeFactorMilli / 1000, { min: 0, max: 9, step: 0.001 }),
  ]);

const varsSection = (local: string, v: CustomVar[] | null) =>
  v?.length
    ? sectionOf(
        'vars',
        local,
        v.map((x) =>
          field(x.name, 'string', x.value, { minBytes: 1, maxBytes: 64, printableAscii: true, excludes: ',:' }),
        ),
      )
    : closed('vars', local, 'This radio’s firmware has no custom variables.');

const megahertz = (kHz: number) => String(kHz / 1000);
export const repeatRanges = (ranges: RadioOptions['repeatFrequencies']) =>
  ranges?.length
    ? ranges.map((r) => [...new Set([r.lowerKHz, r.upperKHz])].map(megahertz).join('–') + ' MHz').join(', ')
    : 'None reported';
const repeatSection = (local: string, v: RadioOptions) =>
  sectionOf('repeat', local, [
    ...(v.clientRepeat === undefined ? [] : [field('clientRepeat', 'bool', v.clientRepeat)]),
    field('frequencies', 'string', repeatRanges(v.repeatFrequencies), { access: 'read-only' }),
    ...(v.pathHashMode === undefined ? [] : [choice('pathHashMode', v.pathHashMode, [0, 1, 2])]),
  ]);

const channelSection = (local: string, v: CoreChannel) =>
  sectionOf(
    `channel.${v.index}`,
    local,
    [
      field('name', 'string', v.name, { minBytes: 1, maxBytes: 32 }),
      field('secret', 'hex', null, { secret: true, redacted: true, set: v.keyConfigured, lengths: [16] }),
      // Not a value of the radio but the third thing its channel route does; only a used slot can be deleted.
      ...(channelUsed(v)
        ? [
            field('delete', 'bool', false, {
              unavailable: v.index === 0 ? 'The primary channel cannot be deleted.' : undefined,
            }),
          ]
        : []),
    ],
    { revision: v.revision },
  );
export const channelUsed = (v: CoreChannel) => v.name !== '' || v.keyConfigured;

/** The settings of a MeshCore backup or of the radio beside it (internal/radios/settings_backup.go localSettings). */
export type CoreSettings = {
  identity?: string;
  version?: number;
  name?: string;
  position?: DeviceSettings['position'];
  policy?: DevicePolicy;
  rf?: RFSettings;
  tuning?: CoreTuning;
  autoAdd?: AutoAdd;
  radioOptions?: Partial<RadioOptions>;
  customVars?: CustomVar[];
  /** One chosen slot, or all of them. Keys are never part of a preview. */
  channel?: { index: number; name: string; keyConfigured: boolean };
  channels?: { index: number; name: string; keyConfigured: boolean }[];
};
/** One section of such settings in the shape a read has; undefined when they do not hold it. */
export function sectionOfSettings(section: string, v: CoreSettings): SettingsSection | undefined {
  const local = v.identity ?? '',
    index = channelIndex(section);
  if (index !== undefined) {
    const slot = v.channels?.find((c) => c.index === index) ?? (v.channel?.index === index ? v.channel : undefined);
    return slot && channelSection(local, { ...slot, revision: '' });
  }
  switch (section) {
    case 'tuning':
      return v.tuning && tuningSection(local, v.tuning);
    case 'autoadd':
      return v.autoAdd && autoAddSection(local, v.autoAdd);
    case 'vars':
      return v.customVars && varsSection(local, v.customVars);
    case 'repeat':
      return v.radioOptions && repeatSection(local, { repeatFrequencies: null, ...v.radioOptions });
  }
  const { name = '', position, policy, rf, version = 0 } = v;
  if (!position || !policy || !rf) return undefined;
  const self = { key: local, name, policy, maxPower: powerLimit, frequency: rf.frequencyKHz / 1000, sf: rf.sf };
  return deviceSection(section, { self, clock: 0, position, rf }, version);
}

/** Reads one settings section from the radio. */
export async function readSection(request: Request, { identity, version }: Companion, section: string) {
  const index = channelIndex(section);
  if (index !== undefined)
    return channelSection(identity, await request<CoreChannel>(`meshcore/channel?index=${index}`));
  if (!['tuning', 'autoadd', 'vars', 'repeat'].includes(section))
    return deviceSection(section, await request<DeviceSettings>('meshcore/device'), version);
  const caps = await request<CoreCapabilities>('meshcore/capabilities');
  const gates: Record<string, string | undefined> = {
    tuning: adminGate(caps, caps.tuning, 7),
    autoadd: adminGate(caps, caps.autoAdd, 9),
    vars: adminGate(caps, caps.customVars, 5),
    repeat: adminGate(caps, caps.clientRepeat, 9),
  };
  const reason = gates[section];
  if (reason) return closed(section, identity, reason);
  if (section === 'tuning') return tuningSection(identity, await request<CoreTuning>('meshcore/tuning'));
  if (section === 'autoadd') return autoAddSection(identity, await request<AutoAdd>('meshcore/autoadd'));
  if (section === 'vars') return varsSection(identity, await request<CustomVar[] | null>('meshcore/customvars'));
  return repeatSection(identity, await request<RadioOptions>('meshcore/radio-options'));
}

// --- Checking ---

/** The client checks of a draft, plus the two rules of a channel that concern more than one field. */
export function coreErrors(s: SettingsSection, d: Draft): Record<string, string> {
  if (d.edits.delete === true) return {};
  const out = clientErrors(s, d);
  if (channelIndex(s.section) === undefined || !dirtyPaths(d).length) return out;
  if (!out.name && (d.edits.name ?? d.baseline.values.name) === '') out.name = 'name: enter a name';
  if (!out.secret && !d.secretEdits.secret)
    out.secret = 'secret: enter the channel’s key; the radio needs it with every change';
  return out;
}

// --- Writing ---

const merged = (d: Draft): Values => ({ ...d.baseline.values, ...d.edits });
const positionOf = (v: Values) => ({
  latE6: Math.round(Number(v.lat) * 1e6),
  lonE6: Math.round(Number(v.lon) * 1e6),
});
const modemOf = (v: Values) => ({
  frequencyKHz: Math.round(Number(v.frequency) * 1000),
  bandwidthHz: Number(v.bandwidth),
  sf: Number(v.sf),
  cr: Number(v.cr),
});
const policyOf = (v: Values, now: DevicePolicy): DevicePolicy => ({
  manualContacts: Number(v.manualContacts),
  location: Number(v.location),
  // The mode for environment readings has no row; it is sent back as the radio has it.
  telemetry: (now.telemetry & ~15) | Number(v.telemetryBase) | (Number(v.telemetryLocation) << 2),
  multiAck: Number(v.multiAck),
});
const tuningOf = (v: Values): CoreTuning => ({
  rxDelayBaseMilli: Math.round(Number(v.rxDelayBase) * 1000),
  airtimeFactorMilli: Math.round(Number(v.airtimeFactor) * 1000),
});
const autoAddOf = (v: Values): AutoAdd => ({
  flags: Object.entries(autoAddBits).reduce((flags, [path, bit]) => (v[path] ? flags | bit : flags), 0),
  ...(v.maxHops === undefined ? {} : { maxHops: Number(v.maxHops) }),
});

/**
 * The one operation a device unit sends. `now` is a read made just before the write: the route checks the whole RF
 * record and the name with every operation, so the parts that belong to other units must be the current ones, also
 * when an earlier unit of the same review just changed them. The unit's own expected values stay those of the draft.
 */
export function deviceBody(section: string, d: Draft, now: DeviceSettings) {
  const before = d.baseline.values,
    after = merged(d);
  const body = { identity: d.baseline.local, expectedName: now.self.name, name: '', syncClock: false, confirm: true };
  const rf = (own: Partial<RFSettings>): RFSettings => ({ ...now.rf, ...own });
  switch (section) {
    case 'name':
      return { ...body, expectedName: before.name, name: after.name };
    case 'position':
      return { ...body, position: positionOf(after), expectedPosition: positionOf(before) };
    case 'modem':
      return { ...body, rf: rf(modemOf(after)), expectedRF: rf(modemOf(before)) };
    case 'power':
      return { ...body, rf: rf({ power: Number(after.power) }), expectedRF: rf({ power: Number(before.power) }) };
    case 'policy':
      return {
        ...body,
        policy: policyOf(after, now.self.policy),
        expectedPolicy: policyOf(before, now.self.policy),
      };
  }
  throw Error(`${section} is not a MeshCore device setting`);
}

/** Sends the changed fields of a unit one request each; a failure after a success says what was already applied. */
async function eachField<T>(d: Draft, labelOf: (path: string) => string, send: (path: string) => Promise<T>) {
  const applied: string[] = [];
  let last: T | undefined;
  for (const path of Object.keys(d.edits)) {
    try {
      last = await send(path);
    } catch (e) {
      throw applied.length ? new PartlyApplied(applied, e) : e;
    }
    applied.push(labelOf(path));
  }
  if (last === undefined) throw Error('Nothing was changed, so nothing was sent.');
  return last;
}

/** Writes one reviewed unit; the answer of every route is the verified read-back. */
export async function applyCore(
  request: Request,
  { version }: Companion,
  view: SettingsSection,
  d: Draft,
  labelOf: (path: string) => string,
): Promise<SettingsSection> {
  const { section } = view,
    local = String(d.baseline.local),
    index = channelIndex(section);
  const base = { identity: local, confirm: true };
  if (index !== undefined) {
    const remove = d.edits.delete === true;
    return channelSection(
      local,
      await request<CoreChannel>('meshcore/channel/set', {
        ...base,
        index,
        expectedName: d.baseline.values.name,
        revision: d.baseline.revision,
        name: remove ? '' : merged(d).name,
        secret: remove ? '' : (d.secretEdits.secret ?? ''),
        delete: remove,
      }),
    );
  }
  switch (section) {
    case 'tuning':
      return tuningSection(
        local,
        await request<CoreTuning>('meshcore/tuning/set', {
          ...base,
          expected: tuningOf(d.baseline.values),
          tuning: tuningOf(merged(d)),
        }),
      );
    case 'autoadd':
      return autoAddSection(
        local,
        await request<AutoAdd>('meshcore/autoadd/set', {
          ...base,
          expected: autoAddOf(d.baseline.values),
          config: autoAddOf(merged(d)),
        }),
      );
    case 'vars':
      return varsSection(
        local,
        await eachField(d, labelOf, (name) =>
          request<CustomVar[] | null>('meshcore/customvars/set', {
            ...base,
            name,
            expected: d.baseline.values[name],
            value: d.edits[name],
          }),
        ),
      );
    case 'repeat':
      return repeatSection(
        local,
        await eachField(d, labelOf, (path) => {
          const was = d.baseline.values[path],
            next = d.edits[path];
          return request<RadioOptions>('meshcore/radio-options/set', {
            ...base,
            ...(path === 'clientRepeat'
              ? { clientRepeat: next, expectedClientRepeat: was }
              : { pathHashMode: Number(next), expectedPathHashMode: Number(was) }),
          });
        }),
      );
  }
  const now = await request<DeviceSettings>('meshcore/device');
  return deviceSection(
    section,
    await request<DeviceSettings>('meshcore/device/set', deviceBody(section, d, now)),
    version,
  );
}

/**
 * The order in which changed sections are written. Repeating only works on some frequencies: it is switched off
 * before the modem changes and switched on after.
 */
export function coreOrder(sections: string[], draftOf: (section: string) => Draft): string[] {
  const order = [
    'name',
    'position',
    'policy',
    'autoadd',
    'repeat-off',
    'modem',
    'power',
    'repeat',
    'channel',
    'tuning',
  ];
  const rank = (section: string) => {
    const key = section === 'repeat' && draftOf(section).edits.clientRepeat === false ? 'repeat-off' : section;
    const at = order.indexOf(channelIndex(key) === undefined ? key : 'channel');
    return at < 0 ? order.length : at;
  };
  return [...sections].sort((a, b) => rank(a) - rank(b) || (channelIndex(a) ?? 0) - (channelIndex(b) ?? 0));
}

// --- Clock: an action, not a draft ---

export type ClockReading = { radioSeconds: number; hostSeconds: number };
export const clockOf = (v: DeviceSettings): ClockReading => ({
  radioSeconds: v.clock,
  hostSeconds: Math.round(Date.now() / 1000),
});
export const readClock = async (request: Request) => clockOf(await request<DeviceSettings>('meshcore/device'));
export async function syncClock(request: Request, { identity }: Companion) {
  const now = await request<DeviceSettings>('meshcore/device');
  return clockOf(
    await request<DeviceSettings>('meshcore/device/set', {
      identity,
      expectedName: now.self.name,
      name: '',
      syncClock: true,
      confirm: true,
    }),
  );
}

/** Seconds between the clocks, whichever is ahead. */
export const clockOff = ({ radioSeconds, hostSeconds }: ClockReading) => Math.abs(radioSeconds - hostSeconds);

/** "3 min behind this computer". A few seconds pass between reading and showing, so they do not count. */
export function clockDifference(reading: ClockReading): string {
  const size = clockOff(reading);
  if (size <= 5) return 'matches this computer';
  const [amount, unit] =
    size < 90
      ? [size, 's']
      : size < 5400
        ? [Math.round(size / 60), 'min']
        : size < 129600
          ? [Math.round(size / 3600), 'h']
          : [Math.round(size / 86400), 'days'];
  return `${amount} ${unit} ${reading.radioSeconds < reading.hostSeconds ? 'behind' : 'ahead of'} this computer`;
}
