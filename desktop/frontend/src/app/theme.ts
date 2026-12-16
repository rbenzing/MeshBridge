// Theme resolution (docs/ux/04-design-system.md §2.2). The preference lives in the Go preferences file; the last
// applied preference is also cached in localStorage so theme-boot.ts can set <html data-theme> before first paint.
export type ThemePreference = 'system' | 'light' | 'dark';
export type ResolvedTheme = 'light' | 'dark';
export const themeCacheKey = 'meshbridge.theme';
export const lightQuery = '(prefers-color-scheme: light)';

export const isThemePreference = (v: unknown): v is ThemePreference => v === 'system' || v === 'light' || v === 'dark';
export function resolveTheme(preference: ThemePreference, prefersLight: boolean): ResolvedTheme {
  return preference === 'system' ? (prefersLight ? 'light' : 'dark') : preference;
}

type Media = {
  matches: boolean;
  addEventListener(t: 'change', f: () => void): void;
  removeEventListener(t: 'change', f: () => void): void;
};
let stopFollowing: (() => void) | undefined;

/**
 * Applies the preference to <html data-theme> immediately (no transition) and, for system, again whenever Windows
 * switches between light and dark app mode.
 */
export function applyTheme(
  preference: ThemePreference,
  root: HTMLElement = document.documentElement,
  media: Media = matchMedia(lightQuery),
) {
  stopFollowing?.();
  stopFollowing = undefined;
  const set = () => {
    const next = resolveTheme(preference, media.matches);
    if (root.dataset.theme === next) return;
    // Instant switch: transitions are suspended while the new colours are computed (base.css), so controls do not
    // fade between themes.
    root.dataset.themeChanging = '';
    root.dataset.theme = next;
    void root.offsetHeight;
    delete root.dataset.themeChanging;
  };
  set();
  if (preference === 'system') {
    media.addEventListener('change', set);
    stopFollowing = () => media.removeEventListener('change', set);
  }
  try {
    localStorage.setItem(themeCacheKey, preference);
  } catch {
    /* no storage: theme-boot then starts from the system theme */
  }
}
