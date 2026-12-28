// Drafts (docs/ux/05-modes-onboarding-config.md §3.3): unsent edits per radio and write unit. They survive tab, page
// and radio switches and are lost only by Discard, a verified apply, closing the app or removing the radio. Secret
// edits live in memory only and are never persisted or logged.
import { createStore } from './store.ts';

/** What the edits are relative to: the values read from the radio and the read's revision. */
export type Baseline = {
  values: Record<string, unknown>;
  revision: string;
  /** The radio the values belong to: a Meshtastic node number or a MeshCore public key. */
  local: number | string;
  readAt: number;
};
export type Draft = {
  baseline: Baseline;
  /** Path -> edited value; present only while it differs from the baseline. */
  edits: Record<string, unknown>;
  /** Path -> new secret; empty means "not changed". */
  secretEdits: Record<string, string>;
  /** Path -> the radio's value when it changed after the field was edited; kept until acknowledged in the review. */
  conflicts: Record<string, unknown>;
};

/** Values as the backend returns them (JSON): deep equality by their JSON form. */
export const sameValue = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

export const newDraft = (baseline: Baseline): Draft => ({ baseline, edits: {}, secretEdits: {}, conflicts: {} });

const without = <T>(r: Record<string, T>, key: string) => {
  if (!(key in r)) return r;
  const { [key]: _, ...rest } = r;
  return rest;
};

export function withEdit(d: Draft, path: string, value: unknown): Draft {
  if (sameValue(value, d.baseline.values[path]))
    return { ...d, edits: without(d.edits, path), conflicts: without(d.conflicts, path) };
  return { ...d, edits: { ...d.edits, [path]: value } };
}

/** Sets a new secret for this draft; undefined forgets it. */
export function withSecret(d: Draft, path: string, value: string | undefined): Draft {
  return {
    ...d,
    secretEdits: value === undefined ? without(d.secretEdits, path) : { ...d.secretEdits, [path]: value },
  };
}

/** The fields this draft would change, edits first in edit order, then secrets. */
export const dirtyPaths = (d: Draft) => [
  ...Object.keys(d.edits),
  ...Object.keys(d.secretEdits).filter((p) => d.secretEdits[p] !== ''),
];

/**
 * Moves a draft onto a fresh read. An edit whose field the radio did not change is kept silently; one the radio
 * changed keeps the user's value and records a conflict; one the radio now already holds is dropped.
 */
export function rebase(d: Draft, next: Baseline): Draft {
  // Another radio answered under the same session: edits made for the first one must not reach it.
  if (next.local !== d.baseline.local) return newDraft(next);
  const edits: Record<string, unknown> = {},
    conflicts: Record<string, unknown> = {};
  for (const [path, value] of Object.entries(d.edits)) {
    const now = next.values[path];
    if (sameValue(now, value)) continue;
    edits[path] = value;
    if (!sameValue(now, d.baseline.values[path])) conflicts[path] = now;
    else if (path in d.conflicts) conflicts[path] = d.conflicts[path];
  }
  return { baseline: next, edits, secretEdits: d.secretEdits, conflicts };
}

/**
 * Moves a draft onto the read-back of its own verified write. What was sent is done, also where the read-back cannot
 * show it (a deleted channel); edits and secrets entered while the write ran stay unsent, and the write itself is not
 * reported as a conflict with them.
 */
export function afterApply(current: Draft, sent: Draft, readBack: Baseline): Draft {
  const moved = rebase(current, readBack);
  return {
    ...moved,
    edits: Object.fromEntries(
      Object.entries(moved.edits).filter(
        ([path, value]) => !(path in sent.edits && sameValue(value, sent.edits[path])),
      ),
    ),
    conflicts: Object.fromEntries(Object.entries(moved.conflicts).filter(([path]) => !(path in sent.edits))),
    secretEdits: Object.fromEntries(
      Object.entries(moved.secretEdits).filter(([path, value]) => value !== sent.secretEdits[path]),
    ),
  };
}

export const acknowledgeConflicts = (d: Draft): Draft => ({ ...d, conflicts: {} });

export const draftKey = (radio: string, unit: string) => `${radio}|${unit}`;
export const draftStore = createStore<Record<string, Draft>>({});

/** Stores a draft, or removes it with undefined. */
export function setDraft(radio: string, unit: string, d: Draft | undefined) {
  const key = draftKey(radio, unit);
  draftStore.set((s) => (d ? { ...s, [key]: d } : without(s, key)));
}
/** Drops every draft of a radio that was removed: another radio can take its name. */
export const dropDrafts = (radio: string) =>
  draftStore.set((s) => {
    const kept = Object.entries(s).filter(([k]) => !k.startsWith(radio + '|'));
    return kept.length === Object.keys(s).length ? s : Object.fromEntries(kept);
  });
/** Updates an existing draft; does nothing when there is none. */
export function updateDraft(radio: string, unit: string, change: (d: Draft) => Draft) {
  const key = draftKey(radio, unit);
  draftStore.set((s) => (key in s ? { ...s, [key]: change(s[key]) } : s));
}
/** Unit id -> draft for one radio; `units` limits it to one protocol's units ("mt:", "mc:"). */
export function draftsFor(radio: string, all = draftStore.get(), units = ''): Record<string, Draft> {
  const prefix = radio + '|';
  return Object.fromEntries(
    Object.entries(all)
      .filter(([k]) => k.startsWith(prefix + units))
      .map(([k, d]) => [k.slice(prefix.length), d]),
  );
}
/** Unsaved fields on one radio, across its units. */
export const unsavedCount = (radio: string, all = draftStore.get(), units = '') =>
  Object.values(draftsFor(radio, all, units)).reduce((n, d) => n + dirtyPaths(d).length, 0);
