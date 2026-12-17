// One settings section as the Configuration page works with it: the fields with their metadata and the values read.
// Meshtastic sections arrive in this shape from the backend; the MeshCore units (units/meshcore.ts) build it from
// their own routes, so both protocols share the panels, the checks, the drafts and the review.
import type { MtField, MtFirmware } from '../bridge/types.ts';
import { dirtyPaths, type Baseline, type Draft } from '../state/drafts.ts';
import { validateField } from './validate.ts';

export type SettingField = MtField & {
  /** Smallest difference the radio can store, e.g. 0.001 for a frequency in MHz kept in kHz. */
  step?: number;
  /** Characters the text must not contain, because the radio uses them as separators. */
  excludes?: string;
  /** Why this radio cannot change the field, e.g. its firmware is too old. The row stays visible with the reason. */
  unavailable?: string;
};
export type SettingsSection = {
  /** The radio the values belong to: a Meshtastic node number or a MeshCore public key. */
  local: Baseline['local'];
  revision: string;
  section: string;
  fields: SettingField[];
  firmware?: MtFirmware;
  /** Why this radio cannot use the section at all; the panel shows this instead of its rows. */
  unavailable?: string;
};

export function baselineOf(s: SettingsSection, now = Date.now()): Baseline {
  return {
    values: Object.fromEntries(s.fields.map((f) => [f.path, f.value])),
    revision: s.revision,
    local: s.local,
    readAt: now,
  };
}

/** The field behind an edit; editing anything else is a programming error, never a silent drop. */
export function editedField(s: SettingsSection, path: string): SettingField {
  const f = s.fields.find((x) => x.path === path);
  if (!f) throw Error(`${path} is not a field of ${s.section}`);
  if (f.access !== 'editable') throw Error(`${path} is not editable`);
  return f;
}

/** Immediate client checks of the edited values (the server stays authoritative); path -> message. */
export function clientErrors(s: SettingsSection, d: Draft): Record<string, string> {
  const out: Record<string, string> = {};
  for (const path of dirtyPaths(d)) {
    const f = editedField(s, path);
    const e = validateField(f, f.secret ? d.secretEdits[path] : d.edits[path]);
    if (e) out[path] = e;
  }
  return out;
}
