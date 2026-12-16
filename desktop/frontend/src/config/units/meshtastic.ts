// Meshtastic section write unit (docs/ux/05-modes-onboarding-config.md §3.1): read meshtastic/section, then
// section/plan and section/set with the same edit. Revision, expected values and the local node come from the
// baseline read; confirm and confirmReboot are added only for the write, after the review's acknowledgements.
import type { MtSection, MtPlan } from '../../bridge/types.ts';
import { dirtyPaths, type Baseline, type Draft } from '../../state/drafts.ts';
import { validateField } from '../validate.ts';

export const mtUnit = (section: string) => `mt:${section}`;
export const sectionOfUnit = (unit: string) => (unit.startsWith('mt:') ? unit.slice(3) : undefined);
export const sectionRoute = (section: string, secrets = false) =>
  `meshtastic/section?section=${encodeURIComponent(section)}${secrets ? '&secrets=1' : ''}`;

export function baselineOf(s: MtSection, now = Date.now()): Baseline {
  return {
    values: Object.fromEntries(s.fields.map((f) => [f.path, f.value])),
    revision: s.revision,
    local: s.local,
    readAt: now,
  };
}

/** session.MeshtasticEdit without the confirmation flags; the plan parses the same edit as the write. */
export type MtEditBody = {
  local: number;
  section: string;
  changes: Record<string, unknown>;
  expected: Record<string, unknown>;
  allowSecrets: boolean;
};
export type MtSetBody = MtEditBody & { revision: string; confirm: true; confirmReboot: boolean };

function editedField(s: MtSection, path: string) {
  const f = s.fields.find((x) => x.path === path);
  if (!f) throw Error(`${path} is not a field of ${s.section}`);
  if (f.access !== 'editable') throw Error(`${path} is not editable`);
  return f;
}

/** Changed non-secret fields with the values read (stale protection), plus secrets edited in this draft. */
export function planBody(s: MtSection, d: Draft): MtEditBody {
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

export function setBody(s: MtSection, d: Draft, plan: MtPlan): MtSetBody {
  return { ...planBody(s, d), revision: d.baseline.revision, confirm: true, confirmReboot: plan.reboot };
}

/** Immediate client checks of the edited values (the server stays authoritative); path -> message. */
export function clientErrors(s: MtSection, d: Draft): Record<string, string> {
  const out: Record<string, string> = {};
  for (const path of dirtyPaths(d)) {
    const f = editedField(s, path);
    const e = validateField(f, f.secret ? d.secretEdits[path] : d.edits[path]);
    if (e) out[path] = e;
  }
  return out;
}
