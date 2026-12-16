// Plain labels and values for Meshtastic fields (review rows, "Was: …"): catalog labels, enum labels and units, with
// the backend metadata deciding what 0 and the extra values mean. Unknown fields keep their raw path (05 §1.4).
import type { MtFieldMeta } from '../../bridge/types.ts';
import type { Describe } from '../review.ts';
import { meshtasticCatalog } from './meshtastic.ts';
import { catalogPath, type FieldEntry } from './types.ts';

const byPath = new Map(meshtasticCatalog.map((e) => [e.path, e]));
export const catalogEntry = (section: string, field: string): FieldEntry | undefined =>
  byPath.get(catalogPath(section, field));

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

/** Label and formatter for the fields of one backend section. */
export function describeField(section: string, fields: readonly MtFieldMeta[]): Describe {
  return (path) => {
    const entry = catalogEntry(section, path),
      meta = fields.find((f) => f.path === path);
    return { label: entry?.label ?? path, format: (v) => formatValue(entry, meta, v) };
  };
}
