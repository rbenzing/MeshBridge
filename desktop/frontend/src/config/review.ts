// Review content of a write unit (docs/ux/05-modes-onboarding-config.md §3.5): Setting · Current · New with catalog
// labels, secrets never shown, invalid rows, conflicts, and impact callouts: from the server plan for Meshtastic, from
// what is being changed for MeshCore, which has no plan.
import type { MtPlan } from '../bridge/types.ts';
import type { ReviewUnit, ReviewImpact } from '../ui/ReviewDialog.tsx';
import { dirtyPaths, type Draft } from '../state/drafts.ts';
import { clientErrors, type SettingsSection } from './section.ts';
import { coreErrors } from './units/meshcore.ts';
import { withoutPath } from './validate.ts';
import { catalogSection } from './catalog/types.ts';

/** Plain label and value formatting for a field path of the unit's section (from the field catalog). */
export type Describe = (path: string) => { label: string; format: (value: unknown) => string };

// Fields whose change moves the radio to another network: nodes that do not match can no longer hear it
// (internal/protocol/meshtastic/settings_rules.go notes). Region moves the frequency band.
const networkFields: Record<string, string[]> = {
  'config.lora': ['region', 'use_preset', 'modem_preset', 'bandwidth', 'spread_factor', 'coding_rate', 'channel_num'],
  'channel.*': ['settings.name', 'settings.psk'],
};
// Fields that change how often or how precisely this radio shares its location.
const locationFields: Record<string, string[]> = {
  'config.position': [
    'gps_mode',
    'position_broadcast_secs',
    'position_broadcast_smart_enabled',
    'broadcast_smart_minimum_distance',
    'broadcast_smart_minimum_interval_secs',
    'position_flags',
  ],
  'channel.*': ['settings.module_settings.position_precision'],
};

export type ReviewInput = {
  unit: string;
  title: string;
  section: SettingsSection;
  draft: Draft;
  /** The server plan for this edit; absent while the draft is invalid, and always for MeshCore. */
  plan?: MtPlan;
  describe: Describe;
};

/** The part every protocol shares: what changes, what is invalid, and what the radio changed meanwhile. */
function baseUnit(
  { unit, title, section, draft, describe }: ReviewInput,
  errors: Record<string, string>,
): ReviewUnit & { impacts: ReviewImpact[] } {
  const changes = dirtyPaths(draft).map((path) => {
    const { label, format } = describe(path),
      f = section.fields.find((x) => x.path === path);
    if (f?.secret) return { setting: label, current: f.set ? 'Set' : 'Not set', next: '', secret: true };
    return { setting: label, current: format(draft.baseline.values[path]), next: format(draft.edits[path]) };
  });
  const invalid = Object.entries(errors).map(([path, message]) => ({
    setting: describe(path).label,
    message: withoutPath(message, path),
  }));
  const conflicts = Object.entries(draft.conflicts).map(([path, value]) => ({
    setting: describe(path).label,
    radio: describe(path).format(value),
  }));
  return {
    id: unit,
    title,
    changes,
    impacts: [],
    restarts: false,
    ...(invalid.length ? { invalid } : {}),
    ...(conflicts.length ? { conflicts } : {}),
  };
}

export function mtReviewUnit(input: ReviewInput): ReviewUnit {
  const { section, draft, plan, describe } = input,
    paths = dirtyPaths(draft),
    key = catalogSection(section.section);
  const review = baseUnit(input, clientErrors(section, draft)),
    { impacts } = review;
  const touches = (fields: Record<string, string[]>) => paths.some((p) => fields[key]?.includes(p));
  // The plan's reason names raw field paths, so the text is built from its reboot fields and the catalog labels.
  if (plan?.reboot)
    impacts.push({
      variant: 'warning',
      title: 'The radio will restart',
      body: `${plan.rebootFields?.length ? `Changing ${plan.rebootFields.map((p) => describe(p).label).join(', ')}` : 'Writing these settings'} restarts the radio. The change is verified after it reconnects.`,
    });
  if (plan?.bluetoothDropOnSet)
    impacts.push({
      variant: 'warning',
      title: 'Bluetooth disconnects',
      body: 'Writing these settings turns Bluetooth off for a moment. A Bluetooth connection drops and has to reconnect.',
    });
  if (touches(networkFields))
    impacts.push(
      key === 'channel.*'
        ? {
            variant: 'warning',
            title: 'Other nodes need the same channel name and key',
            body: 'Only nodes with the same name and key can read this channel. Messages queued for the old channel will not be sent.',
          }
        : {
            variant: 'warning',
            title: 'This radio joins a different network',
            body: 'Nodes that do not use the same settings can no longer hear this radio. Messages queued for the old network will not be sent.',
          },
    );
  if (touches(locationFields))
    impacts.push({
      variant: 'info',
      title: 'Location sharing changes',
      body: 'This changes how often or how precisely this radio shares its location with the mesh.',
    });
  return { ...review, restarts: !!plan?.reboot };
}

const deniesSharing = (v: unknown) => v === false || v === '0';

export function coreReviewUnit(input: ReviewInput): ReviewUnit {
  const { section, draft } = input,
    { edits, baseline } = draft;
  const review = baseUnit(input, coreErrors(section, draft)),
    { impacts } = review;
  const warn = (title: string, body: string) => impacts.push({ variant: 'warning', title, body });
  const note = (title: string, body: string) => impacts.push({ variant: 'info', title, body });
  switch (catalogSection(section.section)) {
    case 'modem':
      warn(
        'This radio joins a different network',
        'Radios that do not use the same settings can no longer hear this one. Reconnect afterwards so MeshBridge can recognise the new network.',
      );
      return { ...review, rfAuthorisation: true };
    case 'power':
      return { ...review, rfAuthorisation: true };
    case 'repeat':
      if (edits.clientRepeat === true)
        warn(
          'This radio will send more often',
          'It passes on the packets it hears for others. That uses airtime everyone shares, and more battery.',
        );
      if ('pathHashMode' in edits)
        note('Older repeaters may drop packets', 'Firmware 1.13 and older only understands IDs of 1 byte.');
      break;
    case 'position':
      note(
        'The position can become public',
        'It is part of this radio’s adverts while “Share location in adverts” is on, and of telemetry for those you allow.',
      );
      break;
    case 'policy':
      if (['location', 'telemetryBase', 'telemetryLocation'].some((p) => p in edits && !deniesSharing(edits[p])))
        warn(
          'This radio shares more with others',
          'Other people can receive its location or readings. What they received cannot be taken back.',
        );
      break;
    case 'autoadd':
      if (edits.overwrite === true)
        warn(
          'Contacts can be replaced',
          'When the list is full, each new contact removes the oldest one that is not a favourite.',
        );
      break;
    case 'channel.*':
      if (edits.delete === true) {
        impacts.push({
          variant: 'critical',
          title: 'The channel and its key are removed from the radio',
          body: 'This radio can no longer read the channel. To join it again you need a copy of the key.',
        });
        // Other edits of the slot are pointless now and are not sent.
        const name = String(baseline.values.name) || 'No name';
        return { ...review, changes: [{ setting: 'Channel', current: name, next: 'Deleted' }] };
      }
      warn(
        'Other radios need the same key',
        'Only radios with exactly this key can read the channel. If the key differs from the stored one, this radio loses access to the old channel. MeshBridge does not show the key again, so keep a copy.',
      );
  }
  return review;
}
