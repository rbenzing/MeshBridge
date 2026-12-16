// Settings search (docs/ux/03 §5.2): which catalog settings a query finds, in the order the page shows them, and
// where a setting lives. Used by the Configuration page's filter and by the command palette's Settings group.
import { meshtasticCatalog } from './catalog/meshtastic.ts';
import { meshtasticTabs, type FieldEntry, type MeshtasticTab } from './catalog/types.ts';
import { panelTitle, tabLabels, tabPanels } from './catalog/layout.ts';
import { panelEntries } from './rows.ts';

/** Every setting in page order: tabs, then their panels, then rows. */
export const orderedSettings: readonly FieldEntry[] = meshtasticTabs.flatMap((tab) =>
  tabPanels(tab).flatMap(panelEntries),
);

const lower = (parts: (string | undefined)[]) => parts.filter(Boolean).join('\n').toLowerCase();
// What a query is compared with, best first: the group's name; the names on screen; other names; the explanation.
const searchText = new Map(
  meshtasticCatalog.map((e) => [
    e.path,
    [
      lower([panelTitle(e.panel), tabLabels[e.tab]]),
      lower([e.label, panelTitle(e.panel), tabLabels[e.tab]]),
      lower([e.path, ...(e.aliases ?? []), ...Object.values(e.optionLabels ?? {})]),
      lower([e.help, e.more]),
    ],
  ]),
);

const wordsOf = (query: string) => query.toLowerCase().split(/\s+/).filter(Boolean);

/** The settings whose names, options, raw path or help contain every word of the query, in page order. */
export function matchSettings(query: string): FieldEntry[] {
  const words = wordsOf(query);
  return words.length
    ? orderedSettings.filter((e) => {
        const texts = searchText.get(e.path)!;
        return words.every((w) => texts.some((t) => t.includes(w)));
      })
    : [];
}

/** How directly a setting matches: 0 by its group, 1 by the names on screen, 2 by another name, 3 by its help (or a mix). */
export function matchLevel(e: FieldEntry, query: string): number {
  const texts = searchText.get(e.path)!,
    at = texts.findIndex((t) => wordsOf(query).every((w) => t.includes(w)));
  return at < 0 ? texts.length - 1 : at;
}

/** Matches with the most direct ones first, otherwise in page order: "position" leads to Position, not to help that mentions it. */
export const bestFirst = (matches: readonly FieldEntry[], query: string) =>
  [...matches].sort((a, b) => matchLevel(a, query) - matchLevel(b, query));

export function matchesPerTab(matches: readonly FieldEntry[]): Partial<Record<MeshtasticTab, number>> {
  const out: Partial<Record<MeshtasticTab, number>> = {};
  for (const e of matches) out[e.tab] = (out[e.tab] ?? 0) + 1;
  return out;
}

/** The slot a channel setting opens when no slot is named: the primary channel is slot 0. */
export const defaultSlot = 0;

/** "Configuration › Radio › LoRa radio"; a panel named like its tab is not repeated. */
export function settingLocation(e: FieldEntry): string {
  const panel = e.tab === 'channels' ? `Channel ${defaultSlot}` : panelTitle(e.panel);
  return ['Configuration', tabLabels[e.tab], ...(panel === tabLabels[e.tab] ? [] : [panel])].join(' › ');
}
