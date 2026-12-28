// Rules of the guided setup (docs/ux/05 §2): when it opens by itself, its steps, how long a radio may take to send its
// settings, and what the last step says about them.
import type { Preferences } from '../../app/preferences.ts';
import { transportLabel } from '../../app/radios.ts';
import { nativeBLE, type Profile, type Radio } from '../../bridge/types.ts';
import { meshcoreLayout, meshtasticLayout, type ConfigLayout } from '../../config/catalog/layout.ts';
import { describeField } from '../../config/catalog/present.ts';
import type { SettingsSection } from '../../config/section.ts';
import type { Fact } from '../../ui/FactList.tsx';
import type { Step } from '../../ui/Stepper.tsx';
import type { ConnectionKind } from '../radios/connection.ts';

/** What the setup is opened for: a radio in the list, or a new one. `welcome` marks the first start of MeshBridge. */
export type SetupTarget = { radio?: string; welcome?: boolean };

/**
 * Whether this start of MeshBridge is the first one. Someone with a saved connection or a connected radio has used it
 * before the setup existed and is not asked anything.
 */
export function startKind(
  p: Preferences,
  radios: readonly Radio[],
  saved: readonly Profile[],
): 'first' | 'existing-data' | 'returning' {
  if (p.onboarding) return 'returning';
  return saved.length || radios.some((r) => r.connected || r.retrying) ? 'existing-data' : 'first';
}

export type StepId = 'connection' | 'find' | 'settings' | 'done';
const titles: Record<StepId, string> = {
  connection: 'Connection',
  find: 'Find your radio',
  settings: 'Settings',
  done: 'Done',
};
const order = Object.keys(titles) as StepId[];
export const stepsAt = (current: StepId): Step[] =>
  order.map((id, i) => ({
    id,
    title: titles[id],
    state: id === current ? 'current' : i < order.indexOf(current) ? 'done' : 'upcoming',
  }));

export const connectionChoices: {
  kind: ConnectionKind;
  icon: 'usb' | 'bluetooth' | 'network' | 'cpu';
  title: string;
  text: string;
}[] = [
  { kind: 'serial', icon: 'usb', title: 'USB', text: 'With a cable to this computer. Works with every radio.' },
  { kind: nativeBLE, icon: 'bluetooth', title: 'Bluetooth', text: 'Without a cable, a few metres away.' },
  { kind: 'tcp', icon: 'network', title: 'Network', text: 'Over Wi-Fi or Ethernet. Meshtastic only.' },
  { kind: 'simulator', icon: 'cpu', title: 'Simulator', text: 'Without a radio, to look around. Nothing is sent.' },
];

/** How long a connected radio may take to send its settings before something is probably wrong. */
export const syncSeconds = 45;
/** A radio that sleeps to save power may take minutes, which the app says by itself. */
export function syncState(r: Radio | undefined, seconds: number): 'ready' | 'waiting' | 'late' | 'lost' {
  if (r?.ready) return 'ready';
  if (!r || !(r.connected || r.retrying)) return 'lost';
  return seconds > syncSeconds && !r.asleep ? 'late' : 'waiting';
}

/** The settings the setup offers, by catalog path; everything else is on the Configuration page. */
export const setupSettings = {
  meshtastic: [
    { section: 'config.lora', title: 'Region', paths: ['config.lora.region'] },
    { section: 'owner', title: 'Name', paths: ['owner.long_name', 'owner.short_name'] },
  ],
  meshcore: [
    { section: 'name', title: 'Name', paths: ['name.name'] },
    { section: 'policy', title: 'Location', paths: ['policy.location'] },
  ],
} as const;

/**
 * What the last step reports. `read` is the last read of a section and `unverified` tells whether a write to it ended
 * without a verified answer, which must never look like a success.
 */
export function outcome(
  r: Radio,
  isSaved: boolean,
  read: (section: string) => SettingsSection | undefined,
  unverified: (section: string) => boolean,
): { facts: Fact[]; noRegion: boolean } {
  const protocol = r.spec.protocol,
    facts: Fact[] = [
      { label: 'Radio', value: r.id },
      { label: 'Connection', value: transportLabel(r.spec) },
      { label: 'Saved for next time', value: isSaved ? 'Yes' : 'No' },
    ];
  let noRegion = false;
  if (protocol === 'raw') return { facts, noRegion };
  const layout: ConfigLayout = protocol === 'meshcore' ? meshcoreLayout : meshtasticLayout;
  for (const { section, paths } of setupSettings[protocol]) {
    const view = read(section);
    if (!view) continue;
    for (const path of paths) {
      const field = view.fields.find((f) => path === `${section}.${f.path}`);
      if (!field) continue;
      const { label, format } = describeField(layout, section, view.fields)(field.path);
      facts.push({ label, value: format(field.value) + (unverified(section) ? ' (not verified)' : '') });
      noRegion ||= path === 'config.lora.region' && field.value === 'UNSET';
    }
  }
  return { facts, noRegion };
}
