// Meshtastic section write unit (docs/ux/05-modes-onboarding-config.md §3.1): read meshtastic/section, then
// section/plan and section/set with the same edit. Revision, expected values and the local node come from the
// baseline read; confirm and confirmReboot are added only for the write, after the review's acknowledgements.
import type { MtPlan } from '../../bridge/types.ts';
import { dirtyPaths, type Baseline, type Draft } from '../../state/drafts.ts';
import { editedField, type SettingsSection } from '../section.ts';

export const sectionRoute = (section: string, secrets = false) =>
  `meshtastic/section?section=${encodeURIComponent(section)}${secrets ? '&secrets=1' : ''}`;

/** session.MeshtasticEdit without the confirmation flags; the plan parses the same edit as the write. */
export type MtEditBody = {
  local: Baseline['local'];
  section: string;
  changes: Record<string, unknown>;
  expected: Record<string, unknown>;
  allowSecrets: boolean;
};
export type MtSetBody = MtEditBody & { revision: string; confirm: true; confirmReboot: boolean };

/** Changed non-secret fields with the values read (stale protection), plus secrets edited in this draft. */
export function planBody(s: SettingsSection, d: Draft): MtEditBody {
  const changes: Record<string, unknown> = {},
    expected: Record<string, unknown> = {};
  let allowSecrets = false;
  for (const path of dirtyPaths(d)) {
    const f = editedField(s, path);
    if (f.secret) {
      if (d.secretEdits[path]) {
        changes[path] = d.secretEdits[path];
        allowSecrets = true;
      }
      continue;
    }
    changes[path] = d.edits[path];
    expected[path] = d.baseline.values[path];
  }
  return { local: d.baseline.local, section: s.section, changes, expected, allowSecrets };
}

export function setBody(s: SettingsSection, d: Draft, plan: MtPlan): MtSetBody {
  return { ...planBody(s, d), revision: d.baseline.revision, confirm: true, confirmReboot: plan.reboot };
}
