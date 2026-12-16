// Pure helpers of the Configuration page rows: which catalog entries a panel shows, the value a row displays
// (the draft's edit, else the radio's value), and what a dependency switches off. No React here, so they are tested
// directly.
import { meshtasticCatalog } from './catalog/meshtastic.ts';
import { catalogSection, type FieldEntry } from './catalog/types.ts';
import type { Draft } from '../state/drafts.ts';

/** The catalog entries of one backend section, in display order. */
export function panelEntries(section: string): FieldEntry[] {
  const panel = catalogSection(section);
  return meshtasticCatalog.filter((e) => e.panel === panel).sort((a, b) => a.order - b.order);
}

/** The backend field path of a catalog entry within its section ('config.lora.hop_limit' -> 'hop_limit'). */
export const fieldName = (section: string, entry: FieldEntry) => entry.path.slice(catalogSection(section).length + 1);

/** What a row shows: the draft's edit while there is one, else the value read from the radio. */
export const effectiveValue = (draft: Draft, name: string) =>
  name in draft.edits ? draft.edits[name] : draft.baseline.values[name];

/** The reason a row is switched off, or undefined when every dependency allows it. Display only: the server still validates. */
export function disabledReason(section: string, entry: FieldEntry, draft: Draft): string | undefined {
  const prefix = catalogSection(section) + '.';
  return entry.dependsOn?.find(
    (d) => !d.when(effectiveValue(draft, d.path.startsWith(prefix) ? d.path.slice(prefix.length) : d.path)),
  )?.reason;
}

/** Text typed into a number field; empty or unreadable text is NaN, which validation reports. */
export const parseNumber = (text: string) => (text.trim() === '' ? NaN : Number(text));

/** "1, 2 3" -> [1,2,3] for repeated numeric fields; unreadable items stay NaN so validation reports them. */
export const parseList = (text: string) =>
  text
    .split(/[,\s]+/)
    .filter(Boolean)
    .map(Number);
export const listText = (value: unknown) => (Array.isArray(value) ? value.join(', ') : '');

export const sameNumber = (a: unknown, b: unknown) =>
  a === b || (typeof a === 'number' && typeof b === 'number' && Number.isNaN(a) && Number.isNaN(b));

/** Sets or clears one bit of a bit-flag value. */
export const withBit = (value: unknown, bit: number, on: boolean) => {
  const v = typeof value === 'number' ? value : 0;
  return on ? (v | bit) >>> 0 : (v & ~bit) >>> 0;
};
export const hasBit = (value: unknown, bit: number) => typeof value === 'number' && (value & bit) !== 0;
