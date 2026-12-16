// Review content for Meshtastic write units (docs/ux/05-modes-onboarding-config.md §3.5): Setting · Current · New with
// catalog labels, secrets never shown, invalid rows, conflicts, and impact callouts from the server plan.
import type { MtSection, MtPlan } from '../bridge/types.ts';
import type { ReviewUnit, ReviewImpact } from '../ui/ReviewDialog.tsx';
import { dirtyPaths, type Draft } from '../state/drafts.ts';
import { clientErrors } from './units/meshtastic.ts';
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

export type MtReviewInput = {
  unit: string;
  title: string;
  section: MtSection;
  draft: Draft;
  /** The server plan for this edit; absent while the draft is invalid (no plan is requested then). */
  plan?: MtPlan;
  describe: Describe;
};

export function mtReviewUnit({ unit, title, section, draft, plan, describe }: MtReviewInput): ReviewUnit {
  const paths = dirtyPaths(draft),
    key = catalogSection(section.section);
  const changes = paths.map((path) => {
    const { label, format } = describe(path),
      f = section.fields.find((x) => x.path === path);
    if (f?.secret) return { setting: label, current: f.set ? 'Set' : 'Not set', next: '', secret: true };
    return { setting: label, current: format(draft.baseline.values[path]), next: format(draft.edits[path]) };
  });
  const errors = clientErrors(section, draft);
  const invalid = Object.entries(errors).map(([path, message]) => ({
    setting: describe(path).label,
    message: withoutPath(message, path),
  }));
  const conflicts = Object.entries(draft.conflicts).map(([path, value]) => ({
    setting: describe(path).label,
    radio: describe(path).format(value),
  }));
  const touches = (fields: Record<string, string[]>) => paths.some((p) => fields[key]?.includes(p));
  const impacts: ReviewImpact[] = [];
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
  return {
    id: unit,
    title,
    changes,
    impacts,
    restarts: !!plan?.reboot,
    ...(invalid.length ? { invalid } : {}),
    ...(conflicts.length ? { conflicts } : {}),
  };
}
