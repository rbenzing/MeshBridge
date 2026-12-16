// Typed wrapper over the GetPreferences/SetPreferences bindings with an in-memory copy
// (docs/ux/07-implementation-plan.md §5.1). The window geometry in the same file is Go-owned and never seen here.
import { preferencesBinding } from '../bridge/native.ts';
import { isThemePreference, type ThemePreference } from './theme.ts';

export type PageLocation = { page: string; tab: string };
export type Preferences = {
  version: 1;
  theme?: ThemePreference;
  experienceLevel?: 'standard' | 'advanced';
  sidebarCollapsed?: boolean;
  onboarding?: { state: 'completed' | 'dismissed'; reason: string; at: string };
  lastRadio?: string;
  lastByRadio?: Record<string, PageLocation>;
  startPage?: 'last' | 'overview';
};
export const defaultPreferences: Preferences = { version: 1 };
export const maxPreferencesBytes = 16 * 1024;

const radioID = /^[a-zA-Z0-9_-]{1,40}$/,
  pageID = /^[a-z-]{1,32}$/,
  tabID = /^[a-z-]{0,32}$/,
  reasonID = /^[a-z0-9-]{0,32}$/;
const rfc3339 = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$/;
const keys = new Set([
  'version',
  'theme',
  'experienceLevel',
  'sidebarCollapsed',
  'onboarding',
  'lastRadio',
  'lastByRadio',
  'startPage',
]);
const isObject = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);

/**
 * The reason a preferences object would be refused, or ''. Mirrors desktop/preferences.go (which stays
 * authoritative), so the renderer never sends what Go refuses and the rules are pinned by tests on both sides.
 */
export function preferencesProblem(p: unknown): string {
  if (!isObject(p)) return 'preferences must be an object';
  const unknown = Object.keys(p).find((k) => !keys.has(k));
  if (unknown) return `unknown preference "${unknown}"`;
  if (p.version !== 1) return 'preferences version must be 1';
  if (p.theme !== undefined && !isThemePreference(p.theme)) return 'theme must be system, light or dark';
  if (p.experienceLevel !== undefined && p.experienceLevel !== 'standard' && p.experienceLevel !== 'advanced')
    return 'experienceLevel must be standard or advanced';
  if (p.startPage !== undefined && p.startPage !== 'last' && p.startPage !== 'overview')
    return 'startPage must be last or overview';
  if (p.sidebarCollapsed !== undefined && typeof p.sidebarCollapsed !== 'boolean')
    return 'sidebarCollapsed must be true or false';
  if (p.onboarding !== undefined) {
    const o = p.onboarding;
    if (!isObject(o) || Object.keys(o).some((k) => !['state', 'reason', 'at'].includes(k)))
      return 'onboarding must hold state, reason and at';
    if (o.state !== 'completed' && o.state !== 'dismissed') return 'onboarding.state must be completed or dismissed';
    if (typeof o.reason !== 'string' || !reasonID.test(o.reason))
      return 'onboarding.reason must be at most 32 lowercase letters, digits or hyphens';
    if (typeof o.at !== 'string' || !rfc3339.test(o.at) || Number.isNaN(Date.parse(o.at)))
      return 'onboarding.at must be an RFC 3339 time';
  }
  if (p.lastRadio !== undefined && (typeof p.lastRadio !== 'string' || !radioID.test(p.lastRadio)))
    return 'lastRadio must be a radio session ID';
  if (p.lastByRadio !== undefined) {
    const m = p.lastByRadio;
    if (!isObject(m)) return 'lastByRadio must be an object';
    const entries = Object.entries(m);
    if (entries.length > 32) return 'lastByRadio holds at most 32 radios';
    for (const [radio, l] of entries)
      if (
        !radioID.test(radio) ||
        !isObject(l) ||
        Object.keys(l).some((k) => k !== 'page' && k !== 'tab') ||
        typeof l.page !== 'string' ||
        !pageID.test(l.page) ||
        typeof l.tab !== 'string' ||
        !tabID.test(l.tab)
      )
        return 'lastByRadio entries must map a radio session ID to a page and tab ID';
  }
  if (new TextEncoder().encode(JSON.stringify(p)).length > maxPreferencesBytes) return 'preferences exceed 16 KiB';
  return '';
}

/** Parses GetPreferences output: '{}' (nothing saved yet) means the defaults. */
export function parsePreferences(text: string): Preferences {
  const v: unknown = JSON.parse(text);
  if (isObject(v) && !Object.keys(v).length) return { ...defaultPreferences };
  const problem = preferencesProblem(v);
  if (problem) throw Error(problem);
  return v as Preferences;
}

let current: Preferences = { ...defaultPreferences };
export const currentPreferences = () => current;

/**
 * Reads the stored preferences once at start-up. Never throws: when the binding is missing, slow or refuses, the
 * defaults are used and the reason is returned for display.
 */
export async function loadPreferences(timeoutMs = 2000): Promise<{ preferences: Preferences; error?: string }> {
  const b = preferencesBinding();
  if (!b)
    return {
      preferences: current,
      error: 'Preferences are unavailable in this window (no preferences binding); defaults are used.',
    };
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    const text = await Promise.race([
      b.get(),
      new Promise<never>((_, reject) => {
        timer = setTimeout(() => reject(Error(`no answer within ${timeoutMs / 1000} s`)), timeoutMs);
      }),
    ]);
    current = parsePreferences(text);
    return { preferences: current };
  } catch (e) {
    return {
      preferences: current,
      error: `Preferences could not be read; defaults are used. ${e instanceof Error ? e.message : String(e)}`,
    };
  } finally {
    clearTimeout(timer);
  }
}

/** Validates and stores the whole preferences object; the copy is updated only after Go accepted it. */
export async function savePreferences(next: Preferences): Promise<void> {
  const problem = preferencesProblem(next);
  if (problem) throw Error(problem);
  const b = preferencesBinding();
  if (!b) throw Error('Preferences are unavailable in this window (no preferences binding).');
  await b.set(JSON.stringify(next));
  current = next;
}

let queue: Promise<unknown> = Promise.resolve();
/**
 * Applies change to the latest accepted copy and saves the result. Updates run one at a time in call order, so a
 * change made while an earlier save still waits for Go builds on that save instead of overwriting it.
 */
export function updatePreferences(change: (p: Preferences) => Preferences): Promise<void> {
  const run = queue.then(() => savePreferences(change(current)));
  queue = run.catch(() => undefined);
  return run;
}
