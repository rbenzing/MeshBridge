import React, { type ReactNode } from 'react';
import { Icon, type IconName } from '../ui/Icon';
import { Kbd } from '../ui/Kbd';
import './shell.css';

/** Pages of the shell (docs/ux/03 §4): the existing views, one page each, in sidebar order. */
export const pages = [
  {
    id: 'messages',
    title: 'Messages',
    icon: 'message-square',
    group: 'workspace',
    description: 'Live chat with the selected radio and the saved history and outbox.',
  },
  {
    id: 'nodes',
    title: 'Nodes & map',
    icon: 'map',
    group: 'workspace',
    description: 'Observed nodes, offline map, topology and telemetry for the selected radio.',
  },
  {
    id: 'configuration',
    title: 'Configuration',
    icon: 'sliders-horizontal',
    group: 'workspace',
    description: 'Read and change the selected radio’s settings.',
  },
  {
    id: 'diagnostics',
    title: 'Diagnostics',
    icon: 'activity',
    group: 'workspace',
    description: 'Raw serial console for the selected radio.',
  },
  {
    id: 'radios',
    title: 'Radios',
    icon: 'radio',
    group: 'application',
    description: 'Radio sessions, connections and saved profiles.',
  },
] as const satisfies readonly {
  id: string;
  title: string;
  icon: IconName;
  group: 'workspace' | 'application';
  description: string;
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
      <div className="shell-brand">MeshBridge</div>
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
                    aria-keyshortcuts={i >= 0 ? `Control+${i + 1}` : undefined}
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

/** Page header: title and the page's fixed one-line description. */
export function PageTitle({ page }: { page: PageId }) {
  const p = pageOf(page);
  return (
    <div className="shell-page-title">
      <h1>{p.title}</h1>
      <p>{p.description}</p>
    </div>
  );
}
