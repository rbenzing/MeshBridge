import type { ExportKind } from './types.ts';

// Methods bound by desktop/native.go and desktop/main.go. No other native entry point exists, and only bridge/
// touches window.go (docs/ux/07-implementation-plan.md §2.1).
export type Native = {
  Request: (route: string, radio: string, body: string) => Promise<string>;
  Export: (kind: ExportKind, contents: string) => Promise<boolean>;
  OpenBackup: () => Promise<string>;
  Confirm: (message: string) => Promise<boolean>;
  SetUnreadTitle: (total: number) => Promise<void>;
  /** Native open dialog, then a validated copy into the map package store. Resolves the package name, '' if cancelled. */
  ImportMapPackage: () => Promise<string>;
  // desktop/preferences.go and window.go. Optional: feature-detected, so a host without them degrades with a reason.
  GetPreferences?: () => Promise<string>;
  SetPreferences?: (prefs: string) => Promise<void>;
  SetCloseGuard?: (message: string) => Promise<void>;
};
declare global {
  interface Window {
    go?: { main?: { Desktop?: Native } };
    /** The part of the Wails runtime that is used; absent in the tests that run in a plain browser. */
    runtime?: { ClipboardSetText?: (text: string) => Promise<boolean> };
  }
}
export function binding(): Native {
  const b = window.go?.main?.Desktop;
  if (!b) throw Error('Native Wails connection unavailable');
  return b;
}
/** Writes through a native save dialog to a new file only. Resolves false when the user cancels. */
export function save(kind: ExportKind, contents: string) {
  return binding().Export(kind, contents);
}
/** Opens an encrypted settings backup through a native open dialog. Resolves '' when the user cancels. */
export function openBackup() {
  return binding().OpenBackup();
}
/** Native Yes/No confirmation (default No). */
export function ask(message: string) {
  return binding().Confirm(message);
}
/** Puts text on the clipboard. Never used for secrets. */
export async function copyText(text: string) {
  const native = window.runtime?.ClipboardSetText;
  if (!native) return navigator.clipboard.writeText(text);
  if (!(await native(text))) throw Error('The clipboard is not available');
}
export function setUnreadTitle(total: number) {
  return binding().SetUnreadTitle(total);
}
/** Imports an offline map package chosen in a native open dialog. Resolves the package name, '' when cancelled. */
export function importMapPackage() {
  return binding().ImportMapPackage();
}
/** The preferences binding pair, or undefined when this host does not provide it. */
export function preferencesBinding() {
  const b = window.go?.main?.Desktop,
    get = b?.GetPreferences,
    set = b?.SetPreferences;
  return typeof get === 'function' && typeof set === 'function'
    ? { get: () => get.call(b), set: (prefs: string) => set.call(b, prefs) }
    : undefined;
}
