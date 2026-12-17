// Plain labels and values for settings (review rows, "Was: …"): catalog labels, enum labels and units, with the
// field metadata deciding what 0 and the extra values mean. Unknown fields keep their raw path (05 §1.4).
import type { MtFieldMeta } from '../../bridge/types.ts';
import type { Describe } from '../review.ts';
import type { ConfigLayout } from './layout.ts';
import { catalogPath, type FieldEntry } from './types.ts';

export const catalogEntry = (layout: ConfigLayout, section: string, field: string): FieldEntry | undefined =>
  layout.catalog.find((e) => e.path === catalogPath(section, field));

/** The extra value firmware treats as "always on" (internal/protocol/meshtastic settings rules, e.g. screen timeout). */
const alwaysOn = 4294967295;

function formatValue(entry: FieldEntry | undefined, meta: MtFieldMeta | undefined, v: unknown): string {
  if (v === null || v === undefined) return 'Not set';
  if (typeof v === 'boolean') return v ? 'On' : 'Off';
  if (Array.isArray(v)) return v.length ? v.map((x) => formatValue(entry, meta, x)).join(', ') : 'None';
  if (typeof v === 'number') {
    if (entry?.editor === 'bitflags' && entry.flags) {
      const set = entry.flags.filter((f) => (v & f.bit) !== 0).map((f) => f.label);
      return set.length ? set.join(', ') : 'None';
    }
    if (v === 0 && meta?.zeroDefault) return 'Firmware default';
    if (v === alwaysOn && meta?.extra?.includes(alwaysOn)) return 'Always on';
    return entry?.unit ? `${v} ${entry.unit}` : String(v);
  }
  if (typeof v === 'string') {
    if (meta?.options) return entry?.optionLabels?.[v] ?? v;
    return v === '' ? 'Empty' : v;
  }
  return JSON.stringify(v);
}

/** Label and formatter for the fields of one section. */
export function describeField(layout: ConfigLayout, section: string, fields: readonly MtFieldMeta[]): Describe {
  return (path) => {
    const entry = catalogEntry(layout, section, path),
      meta = fields.find((f) => f.path === path);
    return { label: entry?.label ?? path, format: (v) => formatValue(entry, meta, v) };
  };
}
