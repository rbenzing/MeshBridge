// What settings writes are doing and what they left behind, per radio. It lives outside the Configuration page because
// the page is rebuilt when another radio is selected: a running write and "Written, unverified" must survive that.
import { createStore } from './store.ts';
import type { WriteOutcome } from '../bridge/errors.ts';

/** What the last attempt to write a section left behind; it stays until the section is read again. */
export type PanelNotice = {
  state: 'unverified' | 'failed';
  message: string;
  outcome?: WriteOutcome;
  /** Labels of the settings that were verified before the failure. */
  applied?: string[];
};
export type Writes = {
  applying: boolean;
  /** Counts finished applies, so open panels read their sections again. */
  finished: number;
  /** Unit id -> notice. */
  notices: Record<string, PanelNotice>;
};

const idle: Writes = { applying: false, finished: 0, notices: {} };
export const writeStore = createStore<Record<string, Writes>>({});
/** A radio's write state; the same object while nothing changed. */
export const writesOf = (radio: string, all = writeStore.get()): Writes => all[radio] ?? idle;

const update = (radio: string, change: (w: Writes) => Writes) =>
  writeStore.set((all) => ({ ...all, [radio]: change(writesOf(radio, all)) }));

export const beginApply = (radio: string) => update(radio, (w) => ({ ...w, applying: true }));
export const endApply = (radio: string) => update(radio, (w) => ({ ...w, applying: false, finished: w.finished + 1 }));
/** Settings were written outside the page (a restored backup): open panels read their sections again. */
export const settingsWritten = (radio: string) => update(radio, (w) => ({ ...w, finished: w.finished + 1 }));
export const addNotices = (radio: string, notices: Record<string, PanelNotice>) =>
  update(radio, (w) => ({ ...w, notices: { ...w.notices, ...notices } }));
export const clearNotice = (radio: string, unit: string) =>
  update(radio, (w) => {
    const { [unit]: _, ...notices } = w.notices;
    return { ...w, notices };
  });
export const clearNotices = (radio: string) => update(radio, (w) => ({ ...w, notices: {} }));
