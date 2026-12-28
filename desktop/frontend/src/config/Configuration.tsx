import React, { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { useStore } from '../state/store';
import { clearNotice } from '../state/writes';
import { settingTarget } from '../state/settingTarget';
import { Banner } from '../ui/Banner';
import { Button } from '../ui/Button';
import { EmptyState } from '../ui/EmptyState';
import { SearchField } from '../ui/SearchField';
import { Tabs, tabPanelProps } from '../ui/Tabs';
import { tabLabels } from './catalog/layout';
import type { ConfigTab, FieldEntry } from './catalog/types';
import type { ConfigModel } from './model';
import { defaultSlot, matchesPerTab } from './search';
import { SettingsPanel, type Arrival, type SettingsPanelProps } from './SettingsPanel';
import { ChannelsTab } from './ChannelsTab';
import { ModulesTab } from './ModulesTab';
import { useReview } from './useReview';
import './configuration.css';

/** What a panel with its own component gets from the page. */
export type SectionPanelProps = Pick<SettingsPanelProps, 'reloadKey' | 'filter' | 'arrival'>;

/**
 * The Configuration page (docs/ux/03 §4.6): tabs of settings panels, one footer for everything unsent. A panel reads
 * its section and keeps edits as drafts; "Review and apply…" lists the drafts with what each change does, and applies
 * them one section at a time. Only a verified read-back counts as success. `model` is the radio's protocol.
 * The search (Ctrl+F) filters the rows of every tab; the command palette opens a single row (`settingTarget`).
 */
export function Configuration({
  radio,
  model,
  panels = {},
  searchSlot,
}: {
  radio: string;
  model: ConfigModel;
  /** Sections that are not a list of settings, such as an action. */
  panels?: Record<string, (p: SectionPanelProps) => ReactNode>;
  /** The page header belongs to the shell; the search is shown there, level with the title. */
  searchSlot: HTMLElement | null;
}) {
  const { layout, search: index } = model;
  const [tab, setTab] = useState<ConfigTab>('general'),
    [module, setModule] = useState(() => layout.tabPanels('modules')[0] ?? '');
  const [query, setQuery] = useState(''),
    [searchKey, setSearchKey] = useState(0),
    [announcement, setAnnouncement] = useState('');
  const [slot, setSlot] = useState<number>(),
    [arrival, setArrival] = useState<Arrival>();
  const root = useRef<HTMLElement>(null),
    searchField = useRef<HTMLInputElement>(null),
    lastStop = useRef(-1);
  const { count, unsent, preparing, problem, blockedBy, finished, notices, discard, openReview, dialog } = useReview(
    radio,
    model,
  );
  const dirtyTabs = useMemo(() => new Set([...unsent].map(layout.tabOf)), [unsent, layout]);
  const matches = useMemo(() => index.match(query), [index, query]);
  const searching = query.trim() !== '';
  const filter = useMemo(() => (searching ? new Set(matches.map((e) => e.path)) : undefined), [searching, matches]);
  const counts = useMemo(() => matchesPerTab(matches), [matches]);
  const modules = useMemo(
    () => layout.tabPanels('modules').filter((m) => !searching || matches.some((e) => e.panel === m)),
    [layout, searching, matches],
  );
  // Enter moves through the rows found, best match first. Channel rows are behind a slot, so the Channels tab is one stop.
  const stops = useMemo(() => {
    const best = index.bestFirst(matches, query);
    return best.filter((e, i) => e.tab !== 'channels' || best.findIndex((x) => x.tab === 'channels') === i);
  }, [index, matches, query]);

  const selectTab = (id: ConfigTab) => {
    setTab(id);
    setArrival(undefined);
  };
  const show = (entry: FieldEntry, focus: boolean) => {
    setTab(entry.tab);
    if (entry.tab === 'modules') setModule(entry.panel);
    if (entry.tab === 'channels' && focus) setSlot((s) => s ?? defaultSlot);
    setArrival({ path: entry.path, focus, onDone: () => setArrival(undefined) });
  };
  const search = (text: string) => {
    const found = index.match(text);
    setQuery(text);
    setArrival(undefined);
    lastStop.current = -1;
    setAnnouncement(
      text.trim()
        ? found.length
          ? `${found.length} setting${found.length === 1 ? ' matches' : 's match'}`
          : 'No settings match'
        : '',
    );
    if (!found.length) return;
    // Go to the tab (and module) of the best match, unless the one on screen has a match as good.
    const best = index.bestFirst(found, text),
      top = best.filter((e) => index.level(e, text) === index.level(best[0], text));
    const shown = top.some((e) => e.tab === tab) ? tab : best[0].tab;
    setTab(shown);
    const inModules = best.filter((e) => e.tab === 'modules');
    if (inModules.length && !inModules.some((e) => e.panel === module)) setModule(inModules[0].panel);
  };
  const nextMatch = () => {
    if (!stops.length) return;
    const at = (lastStop.current = (lastStop.current + 1) % stops.length),
      entry = stops[at];
    if (entry.tab === 'channels') setTab('channels');
    else show(entry, false);
    setAnnouncement(
      `${at + 1} of ${stops.length}: ${entry.tab === 'channels' ? 'Channels' : `${entry.label}, ${layout.panelTitle(entry.panel)}`}`,
    );
  };
  const target = useStore(settingTarget, (s) => s);
  useEffect(() => {
    if (target?.radio !== radio) return;
    settingTarget.set(() => undefined);
    const entry = layout.catalog.find((e) => e.path === target.path);
    if (!entry) return;
    // A search could hide the row that was asked for; a new key empties the field.
    setQuery('');
    setSearchKey((k) => k + 1);
    if (target.tabOnly) selectTab(entry.tab);
    else show(entry, true);
  }, [target, radio]);

  const panel = (section: string) => {
    const shared = { reloadKey: finished, filter, arrival },
      unit = model.unitPrefix + section;
    return (
      panels[section]?.(shared) ?? (
        <SettingsPanel
          key={section}
          model={model}
          radio={radio}
          section={section}
          notice={notices[unit]}
          onClearNotice={() => clearNotice(radio, unit)}
          {...shared}
        />
      )
    );
  };
  // Page shortcuts work wherever focus is, but only while this page is on screen and no dialog is open. The WebView's
  // own find bar and "save page" never open here.
  const shortcuts = useRef<(e: KeyboardEvent) => void>(() => {});
  shortcuts.current = (e) => {
    if (
      !e.ctrlKey ||
      e.altKey ||
      e.shiftKey ||
      !root.current?.getClientRects().length ||
      document.querySelector('dialog[open]')
    )
      return;
    const key = e.key.toLowerCase();
    if (key === 'f') {
      e.preventDefault();
      searchField.current?.focus();
      searchField.current?.select();
    } else if (key === 's') {
      e.preventDefault();
      if (!blockedBy && !preparing) void openReview();
    }
  };
  useEffect(() => {
    const on = (e: KeyboardEvent) => shortcuts.current(e);
    document.addEventListener('keydown', on);
    return () => document.removeEventListener('keydown', on);
  }, []);
  const found = `${matches.length} setting${matches.length === 1 ? ' matches' : 's match'}`;
  return (
    <section ref={root} aria-labelledby="cfg-title" className="cfg mb-surface">
      <h2 id="cfg-title" className="mb-visually-hidden">
        {model.title}
      </h2>
      {searchSlot &&
        createPortal(
          <SearchField
            key={searchKey}
            ref={searchField}
            label="Search settings"
            placeholder="Search settings"
            shortcut="Ctrl+F"
            resultText={searching ? found : ''}
            onSearch={search}
            onNext={nextMatch}
          />,
          searchSlot,
        )}
      <p className="mb-visually-hidden" role="status">
        {announcement}
      </p>
      <Tabs
        label="Configuration sections"
        prefix="cfg"
        selected={tab}
        onSelect={(id) => selectTab(id as ConfigTab)}
        tabs={layout.tabs.map((id) => ({ id, label: tabLabels[id], dirty: dirtyTabs.has(id), count: counts[id] }))}
      />
      <div className="cfg-body" {...tabPanelProps('cfg', tab)}>
        {searching && !counts[tab] && (
          <EmptyState icon="search" title={matches.length ? 'No matches on this tab' : 'No settings match'}>
            {matches.length ? 'The tabs with a number have matches.' : 'Try another word, or part of the name.'}
          </EmptyState>
        )}
        {tab === 'channels' ? (
          <>
            {!!counts.channels && (
              <p className="muted">
                {counts.channels === 1 ? '1 channel setting matches' : `${counts.channels} channel settings match`}.
                Edit a channel to see {counts.channels === 1 ? 'it' : 'them'}.
              </p>
            )}
            <ChannelsTab
              model={model}
              radio={radio}
              reloadKey={finished}
              notices={notices}
              onClearNotice={(unit) => clearNotice(radio, unit)}
              open={slot}
              onOpen={setSlot}
              filter={filter}
              arrival={arrival}
            />
          </>
        ) : tab === 'modules' ? (
          modules.length > 0 && (
            <ModulesTab
              modules={modules}
              selected={module}
              onSelect={(m) => {
                setModule(m);
                setArrival(undefined);
              }}
              unsent={unsent}
              matches={
                searching ? new Map(modules.map((m) => [m, matches.filter((e) => e.panel === m).length])) : undefined
              }
            >
              {panel(module)}
            </ModulesTab>
          )
        ) : (
          layout.tabPanels(tab).map(panel)
        )}
      </div>
      {problem && (
        <Banner variant="error" inline title="Nothing to review yet">
          {problem}
        </Banner>
      )}
      <div className="cfg-footer" role="group" aria-label="Unsaved changes">
        <span className="cfg-footer__summary" role="status">
          {count ? `${count} unsaved change${count === 1 ? '' : 's'}` : 'No unsaved changes'}
        </span>
        <Button variant="ghost" onClick={discard} disabledReason={blockedBy}>
          Discard
        </Button>
        <Button variant="primary" busy={preparing} onClick={() => void openReview()} disabledReason={blockedBy}>
          Review and apply…
        </Button>
      </div>
      {dialog}
    </section>
  );
}
