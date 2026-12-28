import React from 'react';
import type { Preferences } from '../../app/preferences';
import type { ThemePreference } from '../../app/theme';
import type { Radio } from '../../bridge/types';
import { Banner } from '../../ui/Banner';
import { Panel } from '../../ui/Panel';
import { Select } from '../../ui/Select';
import { SettingsRow } from '../../ui/SettingsRow';
import { Switch } from '../../ui/Switch';
import { Tabs, tabPanelProps } from '../../ui/Tabs';
import '../features.css';
import { Outcome } from '../nodes/Outcome';
import { useNodeActions, type NodeActions } from '../nodes/useNodeActions';
import { TechnicalDetails } from '../TechnicalDetails';
import { DataTab } from './DataTab';
import './settings.css';
import { settingsTabs, type SettingsTab } from './tabs';

export type StartPage = NonNullable<Preferences['startPage']>;
export type GeneralSettings = {
  theme: ThemePreference;
  onTheme: (t: ThemePreference) => void;
  startPage: StartPage;
  onStartPage: (p: StartPage) => void;
  /** Unknown until it was read once. */
  notifications?: { enabled: boolean; lastError?: string };
  onNotifications: () => void;
  /** Set while another action runs. */
  busyReason?: string;
};
type SettingsPageProps = GeneralSettings & {
  tab: SettingsTab;
  onTab: (t: SettingsTab) => void;
  radios: Radio[];
  active: string;
};

/**
 * Settings (docs/ux/03 §4.12): how MeshBridge looks and behaves on this computer. Nothing here changes a radio. This
 * part stays while another page is open, because reading a large map file takes a while.
 */
export function SettingsPage({ shown, ...props }: SettingsPageProps & { shown: boolean }) {
  const actions = useNodeActions();
  return shown ? <SettingsView {...props} actions={actions} /> : null;
}

function SettingsView({
  tab,
  onTab,
  radios,
  active,
  actions,
  ...general
}: SettingsPageProps & { actions: NodeActions }) {
  return (
    <div className="feature-page">
      <Tabs
        label="Settings"
        prefix="settings"
        tabs={[...settingsTabs]}
        selected={tab}
        onSelect={(id) => {
          actions.clear();
          onTab(id as SettingsTab);
        }}
      />
      <div className="feature-page" {...tabPanelProps('settings', tab)}>
        {tab === 'general' ? (
          <GeneralTab {...general} />
        ) : (
          <>
            <Outcome actions={actions} />
            <DataTab radios={radios} active={active} actions={actions} />
          </>
        )}
      </div>
    </div>
  );
}

const themes: { value: ThemePreference; label: string }[] = [
  { value: 'system', label: 'Same as Windows' },
  { value: 'light', label: 'Light' },
  { value: 'dark', label: 'Dark' },
];
const startPages: { value: StartPage; label: string }[] = [
  { value: 'last', label: 'The page I used last' },
  { value: 'overview', label: 'Overview' },
];

/** Each choice is used at once; there is nothing to apply. */
function GeneralTab({
  theme,
  onTheme,
  startPage,
  onStartPage,
  notifications,
  onNotifications,
  busyReason,
}: GeneralSettings) {
  return (
    <>
      {notifications?.lastError && (
        <Banner variant="warning" title="Windows did not show a notification">
          <TechnicalDetails>{notifications.lastError}</TechnicalDetails>
        </Banner>
      )}
      <Panel title="Appearance and start">
        <SettingsRow
          label="Theme"
          control={({ id, describedBy }) => (
            <Select
              id={id}
              describedBy={describedBy}
              value={theme}
              options={themes}
              onChange={(v) => onTheme(v as ThemePreference)}
            />
          )}
        />
        <SettingsRow
          label="Open MeshBridge with"
          description="The page you see first when MeshBridge starts. Each radio remembers its own last page."
          control={({ id, describedBy }) => (
            <Select
              id={id}
              describedBy={describedBy}
              value={startPage}
              options={startPages}
              onChange={(v) => onStartPage(v as StartPage)}
            />
          )}
        />
      </Panel>
      <Panel title="Notifications">
        <SettingsRow
          label="Tell me about new messages"
          description="Windows shows how many new messages there are, never what they say or who wrote them."
          more="This is off again after MeshBridge was closed."
          disabledReason={notifications ? undefined : 'This setting is not loaded yet.'}
          control={({ id, describedBy, disabledReason }) => (
            <Switch
              id={id}
              describedBy={describedBy}
              checked={!!notifications?.enabled}
              onChange={onNotifications}
              disabledReason={disabledReason ?? busyReason}
            />
          )}
        />
      </Panel>
    </>
  );
}
