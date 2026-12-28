// Command palette sources (docs/ux/03 §5.1): pages, radio sessions, app actions and the settings of the selected radio.
import type { Command } from '../ui/CommandPalette.tsx';
import type { IconName } from '../ui/Icon.tsx';
import type { Protocol, Radio } from '../bridge/types.ts';
import type { ThemePreference } from './theme.ts';
import { radioSummary } from './radios.ts';
import { meshcoreSearch, meshtasticSearch, type SettingsSearch } from '../config/search.ts';

type PageInfo = {
  id: string;
  title: string;
  icon: IconName;
  group: 'workspace' | 'application';
  aliases?: readonly string[];
  /** Workspace pages have Ctrl+1… by their position. */
  shortcut?: string;
};
export type CommandSources = {
  pages: readonly PageInfo[];
  radios: Radio[];
  active: string;
  /** Set while another action runs; switching radio and app actions wait for it. */
  busyReason?: string;
  notifications?: { enabled: boolean };
  /** Opens a setting of the selected radio by its catalog path. */
  onSetting: (path: string) => void;
  onPage: (id: string) => void;
  onRadio: (id: string) => void;
  onAddRadio: () => void;
  onSetup: () => void;
  onTheme: (t: ThemePreference) => void;
  onNotifications: () => void;
};

/** The settings MeshBridge knows per protocol; a raw serial session has none. */
const searches: Partial<Record<Protocol, SettingsSearch>> = { meshtastic: meshtasticSearch, meshcore: meshcoreSearch };

const themes: [ThemePreference, string][] = [
  ['system', 'Use the system theme'],
  ['light', 'Use the light theme'],
  ['dark', 'Use the dark theme'],
];

export function buildCommands(s: CommandSources): Command[] {
  const workspace = s.pages.filter((p) => p.group === 'workspace');
  const goTo = s.pages.map((p): Command => {
    const i = workspace.indexOf(p);
    return {
      id: 'page:' + p.id,
      group: 'Go to',
      label: p.title,
      icon: p.icon,
      location: p.group === 'workspace' ? 'Selected radio' : 'Application',
      aliases: p.aliases && [...p.aliases],
      shortcut: i >= 0 && i < 9 ? `Ctrl+${i + 1}` : p.shortcut,
      run: () => s.onPage(p.id),
    };
  });
  const radios = s.radios
    .filter((r) => r.id !== s.active)
    .map((r): Command => ({
      id: 'radio:' + r.id,
      group: 'Radios',
      label: `Switch to ${r.id}`,
      icon: 'radio',
      location: radioSummary(r),
      disabledReason: s.busyReason,
      run: () => s.onRadio(r.id),
    }));
  const actions: Command[] = [
    {
      id: 'action:add-radio',
      group: 'Actions',
      label: 'Add radio…',
      icon: 'plus',
      location: 'Radios',
      aliases: ['new radio', 'session'],
      run: s.onAddRadio,
    },
    {
      id: 'action:setup',
      group: 'Actions',
      label: 'Run setup again…',
      icon: 'wrench',
      location: 'Selected radio',
      aliases: ['wizard', 'first steps', 'getting started', 'welcome'],
      run: s.onSetup,
    },
    ...themes.map(([t, label]): Command => ({
      id: 'action:theme-' + t,
      group: 'Actions',
      label,
      icon: t === 'dark' ? 'moon' : t === 'light' ? 'sun' : 'monitor',
      aliases: ['theme', 'appearance', 'dark mode'],
      run: () => s.onTheme(t),
    })),
    {
      id: 'action:notifications',
      group: 'Actions',
      label: s.notifications?.enabled ? 'Turn native notifications off' : 'Turn native notifications on',
      aliases: ['notifications'],
      disabledReason: s.busyReason ?? (s.notifications ? undefined : 'Notification settings are not loaded yet'),
      run: s.onNotifications,
    },
  ];
  const active = s.radios.find((r) => r.id === s.active);
  const search = active && searches[active.spec.protocol];
  const settings =
    active && search
      ? search.ordered.map((e): Command => ({
          id: 'setting:' + e.path,
          group: 'Settings',
          label: e.label,
          icon: 'sliders-horizontal',
          location: search.location(e),
          advanced: e.level === 'advanced',
          aliases: [e.path, e.path.slice(e.panel.length + 1), ...(e.aliases ?? [])],
          text: e.help,
          disabledReason: active.ready ? undefined : 'Connect the radio first',
          run: () => s.onSetting(e.path),
        }))
      : [];
  return [...goTo, ...radios, ...actions, ...settings];
}
