// Settings search (docs/ux/03 §5.2): which catalog settings a query finds, in the order the page shows them, and
// where a setting lives. Used by the Configuration page's filter and by the command palette's Settings group.
import { meshcoreLayout, meshtasticLayout, tabLabels, type ConfigLayout } from './catalog/layout.ts';
import type { ConfigTab, FieldEntry } from './catalog/types.ts';

const lower = (parts: (string | undefined)[]) => parts.filter(Boolean).join('\n').toLowerCase();
const wordsOf = (query: string) => query.toLowerCase().split(/\s+/).filter(Boolean);

/** The slot a channel setting opens when no slot is named: the primary channel is slot 0. */
export const defaultSlot = 0;

export type SettingsSearch = {
  /** Every setting in page order: tabs, then their panels, then rows. */
  ordered: readonly FieldEntry[];
  /** The settings whose names, options, raw path or help contain every word of the query, in page order. */
  match: (query: string) => FieldEntry[];
  /** How directly a setting matches: 0 by its group, 1 by the names on screen, 2 by another name, 3 by its help (or a mix). */
  level: (e: FieldEntry, query: string) => number;
  /** Matches with the most direct ones first, otherwise in page order: "position" leads to Position, not to help that mentions it. */
  bestFirst: (matches: readonly FieldEntry[], query: string) => FieldEntry[];
  /** "Configuration › Radio › LoRa radio"; a panel named like its tab is not repeated. */
  location: (e: FieldEntry) => string;
};

export function createSearch({ tabs, catalog, tabPanels, panelTitle, entries }: ConfigLayout): SettingsSearch {
  const ordered = tabs.flatMap((tab) => tabPanels(tab).flatMap(entries));
  // What a query is compared with, best first: the group's name; the names on screen; other names; the explanation.
  const texts = new Map(
    catalog.map((e) => [
      e.path,
      [
        lower([panelTitle(e.panel), tabLabels[e.tab]]),
        lower([e.label, panelTitle(e.panel), tabLabels[e.tab]]),
        lower([e.path, ...(e.aliases ?? []), ...Object.values(e.optionLabels ?? {})]),
        lower([e.help, e.more]),
      ],
    ]),
  );
  const level = (e: FieldEntry, query: string) => {
    const of = texts.get(e.path)!,
      at = of.findIndex((t) => wordsOf(query).every((w) => t.includes(w)));
    return at < 0 ? of.length - 1 : at;
  };
  return {
    ordered,
    match: (query) => {
      const words = wordsOf(query);
      return words.length
        ? ordered.filter((e) => words.every((w) => texts.get(e.path)!.some((t) => t.includes(w))))
        : [];
    },
    level,
    bestFirst: (matches, query) => [...matches].sort((a, b) => level(a, query) - level(b, query)),
    location: (e) => {
      const panel = e.tab === 'channels' ? `Channel ${defaultSlot}` : panelTitle(e.panel);
      return ['Configuration', tabLabels[e.tab], ...(panel === tabLabels[e.tab] ? [] : [panel])].join(' › ');
    },
  };
}

export const meshtasticSearch = createSearch(meshtasticLayout);
export const meshcoreSearch = createSearch(meshcoreLayout);

export function matchesPerTab(matches: readonly FieldEntry[]): Partial<Record<ConfigTab, number>> {
  const out: Partial<Record<ConfigTab, number>> = {};
  for (const e of matches) out[e.tab] = (out[e.tab] ?? 0) + 1;
  return out;
}
