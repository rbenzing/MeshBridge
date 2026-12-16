// A setting someone asked to open from outside the Configuration page (the command palette). The page takes it as
// soon as it shows that radio, then forgets it.
import { createStore } from './store.ts';

export type SettingTarget = {
  radio: string;
  /** Catalog path, e.g. "config.lora.hop_limit". */
  path: string;
};
export const settingTarget = createStore<SettingTarget | undefined>(undefined);
export const openSetting = (radio: string, path: string) => settingTarget.set(() => ({ radio, path }));
