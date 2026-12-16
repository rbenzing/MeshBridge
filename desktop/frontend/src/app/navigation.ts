// Navigation rules of the shell (docs/ux/03 §4.1 and §5.3): the last page per radio and the global shortcuts.
import type { PageLocation } from './preferences.ts';

const maxRemembered = 32; // preferences.ts accepts at most 32 radios in lastByRadio

/** Records `page` as the radio's last page; the oldest radio is forgotten past the preferences limit. */
export function rememberPage(
  map: Record<string, PageLocation> | undefined,
  radio: string,
  page: string,
): Record<string, PageLocation> {
  const next = { ...map };
  delete next[radio];
  next[radio] = { page, tab: '' };
  const ids = Object.keys(next);
  for (const id of ids.slice(0, Math.max(0, ids.length - maxRemembered))) delete next[id];
  return next;
}

/** The radio's remembered page when it still exists, otherwise `fallback`. */
export function pageFor<P extends string>(
  map: Record<string, PageLocation> | undefined,
  radio: string,
  isPage: (p: string) => p is P,
  fallback: P,
): P {
  const p = map?.[radio]?.page;
  return p !== undefined && isPage(p) ? p : fallback;
}

export type Shortcut =
  { kind: 'palette' } | { kind: 'switcher' } | { kind: 'page'; index: number } | { kind: 'suppress' };
type Keys = { key: string; ctrlKey: boolean; shiftKey: boolean; altKey: boolean; metaKey: boolean };

/**
 * Global shortcuts: Ctrl+K palette, Ctrl+Shift+O radio switcher, Ctrl+1…9 workspace pages in sidebar order.
 * F5, Ctrl+R, Ctrl+Shift+R and Ctrl+P are swallowed: a WebView reload or print would drop the app's state.
 */
export function shortcutFor(e: Keys): Shortcut | undefined {
  if (e.altKey || e.metaKey) return undefined;
  const key = e.key.length === 1 ? e.key.toLowerCase() : e.key;
  if (key === 'F5') return { kind: 'suppress' };
  if (!e.ctrlKey) return undefined;
  if (key === 'r' || (key === 'p' && !e.shiftKey)) return { kind: 'suppress' };
  if (key === 'k' && !e.shiftKey) return { kind: 'palette' };
  if (key === 'o' && e.shiftKey) return { kind: 'switcher' };
  if (!e.shiftKey && /^[1-9]$/.test(key)) return { kind: 'page', index: Number(key) - 1 };
  return undefined;
}
