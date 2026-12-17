// The last read of each settings unit, per radio. The review needs the section behind every draft (field access,
// secrets, the read's revision), including panels on tabs that are no longer on screen.
import { createStore } from './store.ts';
import { draftKey } from './drafts.ts';
import type { SettingsSection } from '../config/section.ts';

export const sectionStore = createStore<Record<string, SettingsSection>>({});

export const rememberSection = (radio: string, unit: string, view: SettingsSection) =>
  sectionStore.set((all) => ({ ...all, [draftKey(radio, unit)]: view }));

export const recalledSection = (radio: string, unit: string, all = sectionStore.get()) => all[draftKey(radio, unit)];
