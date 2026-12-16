// Runs as a classic script before the stylesheets apply and before the app module loads, so the first paint already
// uses the right theme (docs/ux/04-design-system.md §2.2). app/theme.ts reconciles it with the stored preference.
import { themeCacheKey, lightQuery, isThemePreference, resolveTheme } from './app/theme';

let cached: string | null = null;
try {
  cached = localStorage.getItem(themeCacheKey);
} catch {
  /* no storage: use the system theme */
}
document.documentElement.dataset.theme = resolveTheme(
  isThemePreference(cached) ? cached : 'system',
  matchMedia(lightQuery).matches,
);
