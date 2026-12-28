import React, { type ReactNode } from 'react';
import { Icon, type IconName } from '../ui/Icon';
import { Kbd } from '../ui/Kbd';
import './shell.css';

/** Pages of the shell (docs/ux/03 §4) in sidebar order. `aliases` are other words the command palette finds them by. */
export const pages = [
  {
    id: 'overview',
    title: 'Overview',
    icon: 'layout-grid',
    group: 'workspace',
    description: 'How the selected radio is doing, and what needs a look.',
    aliases: ['home', 'dashboard', 'status'],
  },
  {
    id: 'messages',
    title: 'Messages',
    icon: 'message-square',
    group: 'workspace',
    description: 'Conversations on this radio. Messages are stored on this computer.',
    aliases: ['chat', 'conversation', 'direct message', 'outbox', 'history'],
  },
  {
    id: 'nodes',
    title: 'Nodes & map',
    icon: 'map',
    group: 'workspace',
    description: 'What this radio has heard, not the whole mesh.',
    aliases: ['contacts', 'announce', 'advert', 'topology', 'traceroute', 'readings', 'offline map'],
  },
  {
    id: 'configuration',
    title: 'Configuration',
    icon: 'sliders-horizontal',
    group: 'workspace',
    description: 'Read and change the selected radio’s settings.',
  },
  {
    id: 'maintenance',
    title: 'Maintenance',
    icon: 'wrench',
    group: 'workspace',
    description: 'Back up the selected radio’s settings and bring them back.',
    aliases: ['backup', 'restore', 'configuration report'],
  },
  {
    id: 'remote',
    title: 'Remote nodes',
    icon: 'radio-tower',
    group: 'workspace',
    description: 'Look after repeaters, room servers and sensors over the mesh.',
    aliases: ['remote administration', 'repeater', 'room server', 'log in'],
  },
  {
    id: 'diagnostics',
    title: 'Diagnostics',
    icon: 'activity',
    group: 'workspace',
    description: 'Battery, signal and traffic of the selected radio, and its console.',
    aliases: ['device health', 'console', 'log', 'battery'],
  },
  {
    id: 'radios',
    title: 'Radios',
    icon: 'radio',
    group: 'application',
    description: 'The radios MeshBridge talks to and the connections you have saved.',
    aliases: ['connect', 'connection', 'USB', 'Bluetooth', 'saved connections', 'profile'],
  },
  {
    id: 'activity',
    title: 'Activity',
    icon: 'history',
    group: 'application',
    description: 'What MeshBridge has done since it was started, for every radio.',
    aliases: ['jobs', 'recent', 'errors', 'what happened'],
  },
  {
    id: 'settings',
    title: 'Settings',
    icon: 'settings',
    group: 'application',
    description: 'How MeshBridge looks and behaves on this computer.',
    aliases: ['preferences', 'options', 'theme', 'notifications', 'offline maps', 'start page'],
    shortcut: 'Ctrl+,',
  },
  {
    id: 'help',
    title: 'Help',
    icon: 'circle-help',
    group: 'application',
    description: 'First steps, keyboard shortcuts and information about this version.',
    aliases: ['about', 'version', 'licence', 'license', 'shortcuts', 'getting started', 'support'],
    shortcut: 'F1',
  },
] as const satisfies readonly {
  id: string;
  title: string;
  icon: IconName;
  group: 'workspace' | 'application';
  description: string;
  aliases?: readonly string[];
  shortcut?: string;
}[];
export type PageId = (typeof pages)[number]['id'];
export const pageOf = (id: PageId) => pages.find((p) => p.id === id)!;
export const isPageId = (id: string): id is PageId => pages.some((p) => p.id === id);
/** Workspace pages in sidebar order: Ctrl+1 opens the first. */
export const workspacePages = pages.filter((p) => p.group === 'workspace');

const groups = [
  ['workspace', 'Selected radio'],
  ['application', 'Application'],
] as const;

/** Sidebar: brand, the radio switcher, the command palette button and one button per page. */
export function Sidebar({
  switcher,
  page,
  onPage,
  onPalette,
}: {
  switcher: ReactNode;
  page: PageId;
  onPage: (p: PageId) => void;
  onPalette: () => void;
}) {
  return (
    <aside className="shell-sidebar">
      <div className="shell-brand">
        <img src="icon.svg" alt="" />
        MeshBridge
      </div>
      {switcher}
      <button type="button" className="shell-palette-button" onClick={onPalette} aria-keyshortcuts="Control+K">
        <Icon name="search" />
        <span>Search</span>
        <Kbd keys="Ctrl+K" />
      </button>
      <nav aria-label="Pages">
        {groups.map(([group, label]) => (
          <div key={group} className="shell-group" role="group" aria-label={label}>
            <p className="shell-group-label" aria-hidden="true">
              {label}
            </p>
            {pages
              .filter((p) => p.group === group)
              .map((p) => {
                const i = workspacePages.findIndex((w) => w.id === p.id);
                return (
                  <button
                    key={p.id}
                    type="button"
                    aria-current={page === p.id ? 'page' : undefined}
                    aria-keyshortcuts={
                      i >= 0 ? `Control+${i + 1}` : 'shortcut' in p ? p.shortcut.replace('Ctrl', 'Control') : undefined
                    }
                    onClick={() => onPage(p.id)}
                  >
                    <Icon name={p.icon} />
                    {p.title}
                  </button>
                );
              })}
          </div>
        ))}
      </nav>
    </aside>
  );
}

/** Page header: title and the page's fixed one-line description, with the page's own tools at the right. */
export function PageTitle({ page, tools }: { page: PageId; tools?: ReactNode }) {
  const p = pageOf(page);
  return (
    <div className="shell-page-title">
      <div>
        <h1>{p.title}</h1>
        <p>{p.description}</p>
      </div>
      {tools}
    </div>
  );
}
