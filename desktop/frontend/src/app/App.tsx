import React, { useCallback, useEffect, useRef, useState } from 'react';
import { api, message } from '../bridge/api';
import { setUnreadTitle } from '../bridge/native';
import type { Profile, Radio, UnreadSummary } from '../bridge/types';
import { usePoll } from '../state/usePoll';
import { Confirmation } from './Confirmation';
import { RadioWorkspace } from './RadioWorkspace';
import { ActivityPage } from '../features/activity/ActivityPage';
import { HelpPage } from '../features/help/HelpPage';
import { RadiosPage } from '../features/radios/RadiosPage';
import { useRadioActions } from '../features/radios/useRadioActions';
import { SetupPage } from '../features/setup/SetupPage';
import { startKind, type SetupTarget } from '../features/setup/setup';
import { SettingsPage, type StartPage } from '../features/settings/SettingsPage';
import { updatePreferences, currentPreferences, type Preferences } from './preferences';
import { applyTheme, type ThemePreference } from './theme';
import { Sidebar, PageTitle, pages, pageOf, isPageId, workspacePages, type PageId } from './shell';
import { RadioSwitcher } from './RadioSwitcher';
import { JobsStatus } from './JobsStatus';
import { buildCommands } from './commands';
import { rememberPage, pageFor, shortcutFor, startPageFor } from './navigation';
import { openSetting } from '../state/settingTarget';
import { Banner } from '../ui/Banner';
import { Breadcrumb } from '../ui/Breadcrumb';
import { CommandPalette } from '../ui/CommandPalette';
import type { PanelTarget } from '../features/radios/ConnectionPanel';
import type { SettingsTab } from '../features/settings/tabs';
import { TechnicalDetails } from '../features/TechnicalDetails';

type Notification = { enabled: boolean; lastError?: string };

/** The window: the sidebar, the pages that belong to no radio, the workspace of the selected radio and the status bar. */
export function App({ startupError = '' }: { startupError?: string }) {
  const [version, setVersion] = useState(''),
    [radios, setRadios] = useState<Radio[]>([]),
    [profiles, setProfiles] = useState<Profile[]>([]),
    [active, setActive] = useState('default'),
    // What does not work at the moment and belongs to no page: a title and the original text of the error.
    [problems, setProblems] = useState<Record<string, string>>(
      startupError ? { 'MeshBridge started with its default settings': startupError } : {},
    ),
    [unread, setUnread] = useState<UnreadSummary>(),
    [notification, setNotification] = useState<Notification>();
  const [page, setPage] = useState<PageId>(() => startPageFor(currentPreferences(), 'default', isPageId, 'overview'));
  const [theme, setThemeChoice] = useState<ThemePreference>(() => currentPreferences().theme ?? 'system'),
    [startPage, setStartPage] = useState<StartPage>(() => currentPreferences().startPage ?? 'last'),
    [settingsTab, setSettingsTab] = useState<SettingsTab>('general');
  const [switcherOpen, setSwitcherOpen] = useState(false),
    [paletteOpen, setPaletteOpen] = useState(false),
    [announcement, setAnnouncement] = useState(''),
    [radioPanel, setRadioPanel] = useState<PanelTarget>(),
    // The guided setup takes the place of the page until it is left. Every start is a new one.
    [setup, setSetup] = useState<SetupTarget & { start: number }>();
  const content = useRef<HTMLElement>(null);
  const newestReload = useRef<Promise<void>>(),
    restored = useRef(false);
  /** Shows a problem under its title until the same thing works again (no `error`). */
  const report = useCallback((title: string, error?: unknown) => {
    setProblems((now) => {
      const { [title]: was, ...others } = now;
      if (error === undefined) return was === undefined ? now : others;
      return was === message(error) ? now : { ...now, [title]: message(error) };
    });
  }, []);
  /** Reads the radios, the saved connections and the unread count. One overtaken by a newer reload ends with that one,
   * so the lists are always up to date afterwards. */
  const reload = useCallback(() => {
    const load = async () => {
      try {
        const [r, p, u] = await Promise.all([
          api<Radio[]>('radios'),
          api<Profile[]>('profiles'),
          api<UnreadSummary>('history/unread'),
        ]);
        if (newestReload.current !== own) return newestReload.current;
        setRadios(r ?? []);
        setProfiles(p ?? []);
        setUnread(u);
        report('The list of radios could not be read');
      } catch (e) {
        if (newestReload.current !== own) return newestReload.current;
        report('The list of radios could not be read', e);
      }
    };
    const own: Promise<void> = load();
    newestReload.current = own;
    return own;
  }, [report]);
  // Sessions and the unread count behind the window title keep their pace while the window is hidden.
  usePoll(reload, 1200, { keepWhenHidden: true });
  useEffect(() => {
    api<{ version: string }>('version').then(
      (v) => setVersion(v.version),
      (e) => report('The version of MeshBridge could not be read', e),
    );
  }, [report]);
  const refreshNotification = useCallback(async () => {
    try {
      setNotification(await api<Notification>('notifications'));
      report('The notification setting could not be read');
    } catch (e) {
      report('The notification setting could not be read', e);
    }
  }, [report]);
  usePoll(refreshNotification, 2000);
  const total = unread?.total;
  useEffect(() => {
    if (total === undefined) return;
    const title = 'The unread count in the title bar is out of date';
    setUnreadTitle(total).then(
      () => report(title),
      (e) => report(title, e),
    );
  }, [total, report]);
  const remember = useCallback(
    (change: (p: Preferences) => Partial<Preferences>) => {
      const title = 'Your last choice was not saved';
      updatePreferences((p) => ({ ...p, ...change(p) })).then(
        () => report(title),
        (e) => report(title, e),
      );
    },
    [report],
  );
  const openSetup = useCallback((target: SetupTarget) => setSetup({ ...target, start: Date.now() }), []);
  /** A decision about the setup is kept, so that it opens by itself only once. */
  const rememberSetup = useCallback(
    (state: 'completed' | 'dismissed', reason = '') =>
      remember((p) => (p.onboarding ? {} : { onboarding: { state, reason, at: new Date().toISOString() } })),
    [remember],
  );
  const navigate = useCallback(
    (p: PageId) => {
      setSetup(undefined);
      setPage(p);
      remember((s) => ({ lastByRadio: rememberPage(s.lastByRadio, active, p) }));
    },
    [active, remember],
  );
  // Switching keeps each radio's last page (docs/ux/03 §4.1); a radio without one keeps the current page.
  const switchRadio = useCallback(
    (id: string, announce = true, next = pageFor(currentPreferences().lastByRadio, id, isPageId, page)) => {
      setSetup(undefined);
      setActive(id);
      setPage(next);
      remember((s) => ({
        lastRadio: id,
        lastByRadio: rememberPage(rememberPage(s.lastByRadio, active, page), id, next),
      }));
      if (announce) setAnnouncement(`Switched to ${id}`);
    },
    [active, page, remember],
  );
  /** The radio becomes the selected one; the page stays, because connecting can end while any page is open. */
  const selectRadio = useCallback(
    (id: string) => {
      setActive(id);
      remember(() => ({ lastRadio: id }));
      setAnnouncement(`Switched to ${id}`);
    },
    [remember],
  );
  // Connecting goes on, and one action at a time holds, whichever page started it.
  const radioActions = useRadioActions({ radios, reload, onSelect: selectRadio });
  /** Shows how a radio is doing. */
  const openRadio = useCallback(
    (id: string) => {
      setSetup(undefined);
      setActive(id);
      setPage('overview');
      remember((s) => ({ lastRadio: id, lastByRadio: rememberPage(s.lastByRadio, id, 'overview') }));
      if (id !== active) setAnnouncement(`Switched to ${id}`);
    },
    [active, remember],
  );
  // The app starts on "default" (the only session that survives a restart) and moves to the remembered radio once
  // the first session list shows it still exists; a radio removed elsewhere falls back to "default".
  useEffect(() => {
    if (!radios.length) return;
    if (!restored.current) {
      restored.current = true;
      // Unreadable preferences are reported and left alone; they do not make someone a new user.
      const kind = startupError ? 'returning' : startKind(currentPreferences(), radios, profiles);
      if (kind === 'existing-data') rememberSetup('dismissed', kind);
      if (kind === 'first') openSetup({ radio: 'default', welcome: true });
      const last = currentPreferences().lastRadio;
      if (last && last !== active && radios.some((r) => r.id === last)) {
        switchRadio(last, false, startPageFor(currentPreferences(), last, isPageId, 'overview'));
        return;
      }
    }
    if (!radios.some((r) => r.id === active)) switchRadio('default', false);
  }, [radios, profiles, active, switchRadio, startupError, rememberSetup, openSetup]);
  const addRadio = useCallback(() => {
    navigate('radios');
    openSetup({});
  }, [navigate, openSetup]);
  const setupRadio = () => openSetup({ radio: active });
  const setTheme = useCallback(
    (t: ThemePreference) => {
      applyTheme(t);
      setThemeChoice(t);
      remember(() => ({ theme: t }));
    },
    [remember],
  );
  const switching = useRef(false);
  const toggleNotifications = async () => {
    if (switching.current) return;
    switching.current = true;
    const title = 'The notification setting was not changed';
    try {
      await api('notifications/set', 'default', { enabled: !notification?.enabled });
      report(title);
      await refreshNotification();
    } catch (e) {
      report(title, e);
    } finally {
      switching.current = false;
    }
  };
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const s = shortcutFor(e);
      if (!s) return;
      if (s.kind === 'suppress') {
        e.preventDefault();
        return;
      }
      if (document.querySelector('dialog:modal')) return; // an open dialog is answered first
      if (s.kind === 'palette') {
        e.preventDefault();
        setSwitcherOpen(false);
        setPaletteOpen(true);
      } else if (s.kind === 'switcher') {
        e.preventDefault();
        setSwitcherOpen(true);
      } else if (s.kind === 'application') {
        e.preventDefault();
        navigate(s.page);
      } else {
        const p = workspacePages[s.index];
        if (p) {
          e.preventDefault();
          navigate(p.id);
        }
      }
    };
    addEventListener('keydown', onKey, true);
    return () => removeEventListener('keydown', onKey, true);
  }, [navigate]);
  const selected = radios.find((r) => r.id === active);
  const commands = buildCommands({
    pages,
    radios,
    active,
    notifications: notification,
    onPage: (id) => {
      if (isPageId(id)) navigate(id);
    },
    onSetting: (path) => {
      navigate('configuration');
      openSetting(active, path);
    },
    onRadio: (id) => switchRadio(id),
    onAddRadio: addRadio,
    onSetup: setupRadio,
    onTheme: setTheme,
    onNotifications: toggleNotifications,
  });
  const [searchSlot, setSearchSlot] = useState<HTMLElement | null>(null);
  // No page is shown while the setup is open; the sidebar still tells where it was opened.
  const shown = setup ? undefined : page,
    info = pageOf(page);
  const crumbs = setup
    ? setup.radio
      ? []
      : [{ label: 'Radios', onSelect: () => navigate('radios') }, { label: 'Add radio' }]
    : info.group === 'workspace'
      ? [{ label: active, onSelect: () => navigate('radios') }, { label: info.title }]
      : [];
  const switcher = (
    <RadioSwitcher
      radios={radios}
      active={active}
      unread={unread}
      open={switcherOpen}
      onOpenChange={setSwitcherOpen}
      onSwitch={(id) => switchRadio(id)}
      onAdd={addRadio}
      onManage={() => navigate('radios')}
    />
  );
  return (
    <div className="shell">
      <a
        className="shell-skip"
        href="#content"
        onClick={(e) => {
          e.preventDefault();
          content.current?.focus();
        }}
      >
        Skip to content
      </a>
      <Sidebar switcher={switcher} page={page} onPage={navigate} onPalette={() => setPaletteOpen(true)} />
      <div className="shell-main">
        <main ref={content} id="content" tabIndex={-1} className="shell-content">
          {/* A single crumb would only repeat the page title, so application pages show none. */}
          {crumbs.length > 1 && <Breadcrumb items={crumbs} />}
          {setup ? (
            <PageTitle
              title={setup.welcome ? 'Welcome to MeshBridge' : setup.radio ? 'Radio setup' : 'Add radio'}
              description="A few steps. You can leave at any time and change everything later."
            />
          ) : (
            <PageTitle
              title={info.title}
              description={info.description}
              tools={<div ref={setSearchSlot} className="cfg-search" hidden={page !== 'configuration'} />}
            />
          )}
          {/* Problems that belong to no page stay visible whichever page is open. */}
          {Object.entries(problems).map(([title, text]) => (
            <Banner key={title} variant="error" raised title={title}>
              <TechnicalDetails>{text}</TechnicalDetails>
            </Banner>
          ))}
          {setup && (
            <SetupPage
              key={setup.start}
              target={setup}
              radios={radios}
              saved={profiles}
              actions={radioActions}
              onCompleted={() => rememberSetup('completed')}
              onLeave={() => {
                rememberSetup('dismissed', 'skipped');
                setSetup(undefined);
              }}
              onPage={navigate}
            />
          )}
          <RadiosPage
            shown={shown === 'radios'}
            radios={radios}
            saved={profiles}
            active={active}
            unread={unread}
            panel={radioPanel}
            onPanel={setRadioPanel}
            onAdd={addRadio}
            actions={radioActions}
            onOpen={openRadio}
          />
          {shown === 'activity' && <ActivityPage />}
          <SettingsPage
            shown={shown === 'settings'}
            tab={settingsTab}
            onTab={setSettingsTab}
            radios={radios}
            active={active}
            theme={theme}
            onTheme={setTheme}
            startPage={startPage}
            onStartPage={(p) => {
              setStartPage(p);
              remember(() => ({ startPage: p }));
            }}
            notifications={notification}
            onNotifications={toggleNotifications}
          />
          {shown === 'help' && <HelpPage version={version} onSetup={setupRadio} onPage={navigate} />}
          <div role="status">
            {selected?.asleep && (
              <Banner variant="info" title="The radio is asleep to save power" testId="radio-asleep">
                MeshBridge connects as soon as it wakes, usually within 5 minutes. To connect now, press the button on
                the radio.
              </Banner>
            )}
          </div>
          <RadioWorkspace
            key={active}
            radio={active}
            page={shown}
            onPage={navigate}
            initial={selected}
            saved={profiles}
            actions={radioActions}
            notificationError={notification?.lastError}
            onConnection={() => {
              navigate('radios');
              setRadioPanel({ kind: 'radio', id: active });
            }}
            onSetup={setupRadio}
            onSettings={(tab) => {
              setSettingsTab(tab);
              navigate('settings');
            }}
            searchSlot={searchSlot}
          />
        </main>
        <footer className="shell-status">
          <span id="status" role="status">
            {selected?.connected ? 'Connected' : selected?.retrying ? 'Reconnecting' : 'Disconnected'}
          </span>
          <span className="shell-status-extra">Radio “{active}”</span>
          <span className="shell-status-end">
            <JobsStatus onAll={() => navigate('activity')} />
          </span>
          <span role="status">{unread?.total ?? 0} unread across all histories</span>
          <span className="shell-status-extra">v{version || '…'}</span>
        </footer>
      </div>
      <p className="mb-visually-hidden" role="status">
        {announcement}
      </p>
      <Confirmation />
      {paletteOpen && <CommandPalette commands={commands} onClose={() => setPaletteOpen(false)} />}
    </div>
  );
}
