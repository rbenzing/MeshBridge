export const settingsTabs = [
  { id: 'general', label: 'General' },
  { id: 'data', label: 'Maps & data' },
] as const;
export type SettingsTab = (typeof settingsTabs)[number]['id'];
