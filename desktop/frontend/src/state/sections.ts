// The last read of each Meshtastic section, per radio. The review needs the section behind every draft (field
// access, secrets, the read's revision), including panels on tabs that are no longer on screen.
import { createStore } from './store.ts';
import type { MtSection } from '../bridge/types.ts';

export const sectionStore = createStore<Record<string, MtSection>>({});
export const sectionKey = (radio: string, section: string) => `${radio}|${section}`;

export const rememberSection = (radio: string, view: MtSection) =>
  sectionStore.set((all) => ({ ...all, [sectionKey(radio, view.section)]: view }));

export const recalledSection = (radio: string, section: string, all = sectionStore.get()) =>
  all[sectionKey(radio, section)];
