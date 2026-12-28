import React, { useState, useEffect, useRef, useCallback } from 'react';
import { createRoot } from 'react-dom/client';
import {
  api,
  bleProblem,
  setUnreadTitle,
  message,
  type State,
  type Radio,
  type Profile,
  type Log,
  type UnreadSummary,
} from './api';
import { usePoll, type Run } from './ui';
import { ConfigurationPage } from './config/ConfigurationPage';
import { ActivityPage } from './features/activity/ActivityPage';
import { Console } from './features/diagnostics/Console';
import { DiagnosticsPage } from './features/diagnostics/DiagnosticsPage';
import { HelpPage } from './features/help/HelpPage';
import { MaintenancePage } from './features/maintenance/MaintenancePage';
import { MessagesPage } from './features/messages/MessagesPage';
import { NodesPage, type NodesTab } from './features/nodes/NodesPage';
import type { Destination } from './features/overview/overview';
import { OverviewPage } from './features/overview/OverviewPage';
import { RemotePage } from './features/remote/RemotePage';
import type { PanelTarget } from './features/radios/ConnectionPanel';
import { ConnectionProblem } from './features/radios/ConnectionProblem';
import { RadiosPage } from './features/radios/RadiosPage';
import { useRadioActions, type RadioActions } from './features/radios/useRadioActions';
import { SetupPage } from './features/setup/SetupPage';
import { startKind, type SetupTarget } from './features/setup/setup';
import { SettingsPage, type StartPage } from './features/settings/SettingsPage';
import type { SettingsTab } from './features/settings/tabs';
import { TechnicalDetails } from './features/TechnicalDetails';
import { loadPreferences, updatePreferences, currentPreferences, type Preferences } from './app/preferences';
import { applyTheme, type ThemePreference } from './app/theme';
import { Sidebar, PageTitle, pages, pageOf, isPageId, workspacePages, type PageId } from './app/shell';
import { RadioSwitcher } from './app/RadioSwitcher';
import { JobsStatus } from './app/JobsStatus';
import { buildCommands } from './app/commands';
import { rememberPage, pageFor, shortcutFor, startPageFor } from './app/navigation';
import { openSetting } from './state/settingTarget';
import { Banner } from './ui/Banner';
import { Breadcrumb } from './ui/Breadcrumb';
import { CommandPalette } from './ui/CommandPalette';

type Notification = { enabled: boolean; lastError?: string };

const busyNote = 'Another action is running. Switch radios when it finishes.';

function App({ startupError = '' }: { startupError?: string }) {
  const [version, setVersion] = useState(''),
    [radios, setRadios] = useState<Radio[]>([]),
    [profiles, setProfiles] = useState<Profile[]>([]),
    [active, setActive] = useState('default'),
    [error, setError] = useState(startupError),
    [busy, setBusy] = useState(false),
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
  const running = useRef(false),
    newestReload = useRef<Promise<void>>(),
    restored = useRef(false);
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
      } catch (e) {
        if (newestReload.current !== own) return newestReload.current;
        setError(message(e));
      }
    };
    const own: Promise<void> = load();
    newestReload.current = own;
    return own;
  }, []);
  // Sessions and the unread count behind the window title keep their pace while the window is hidden.
  usePoll(reload, 1200, { keepWhenHidden: true });
  useEffect(() => {
    api<{ version: string }>('version').then(
      (v) => setVersion(v.version),
      (e) => setError(message(e)),
    );
  }, []);
  const refreshNotification = useCallback(async () => {
    try {
      setNotification(await api<Notification>('notifications'));
    } catch (e) {
      setError(message(e));
    }
  }, []);
  usePoll(refreshNotification, 2000);
  const total = unread?.total;
  useEffect(() => {
    if (total !== undefined) setUnreadTitle(total).catch((e) => setError(message(e)));
  }, [total]);
  const run: Run = (task) => {
    if (running.current) return;
    running.current = true;
    setBusy(true);
    setError('');
    void task()
      .catch((e) => setError(message(e)))
      .finally(() => {
        running.current = false;
        setBusy(false);
      });
  };
  const remember = useCallback((change: (p: Preferences) => Partial<Preferences>) => {
    updatePreferences((p) => ({ ...p, ...change(p) })).catch((e) =>
      setError(`Preferences were not saved: ${message(e)}`),
    );
  }, []);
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
  const toggleNotifications = () =>
    run(async () => {
      await api('notifications/set', 'default', { enabled: !notification?.enabled });
      await refreshNotification();
    });
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const s = shortcutFor(e);
      if (!s) return;
      if (s.kind === 'suppress') {
        e.preventDefault();
        return;
      }
      if (s.kind === 'palette') {
        e.preventDefault();
        setSwitcherOpen(false);
        setPaletteOpen(true);
        return;
      }
      if (paletteOpen) return; // the palette is modal
      if (s.kind === 'switcher') {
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
  }, [paletteOpen, navigate]);
  const selected = radios.find((r) => r.id === active);
  const commands = buildCommands({
    pages,
    radios,
    active,
    busyReason: busy ? busyNote : undefined,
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
      blockedReason={busy ? busyNote : undefined}
      onSwitch={(id) => switchRadio(id)}
      onAdd={addRadio}
      onManage={() => navigate('radios')}
    />
  );
  return (
    <div className="shell">
      <Sidebar switcher={switcher} page={page} onPage={navigate} onPalette={() => setPaletteOpen(true)} />
      <div className="shell-main">
        <main className="shell-content">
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
          {/* Errors from any page's action stay visible whichever page is open. */}
          <p className="error" role="alert">
            {error}
          </p>
          {bleProblem(error) && <ConnectionProblem error={error} />}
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
            busyReason={busy ? 'Another action is running.' : undefined}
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
            run={run}
            busy={busy}
          />
        </main>
        <footer className="shell-status">
          <span id="status" role="status">
            {selected?.connected ? 'Connected' : selected?.retrying ? 'Reconnecting' : 'Disconnected'}
          </span>
          <span>Radio “{active}”</span>
          <span className="shell-status-end">
            <JobsStatus onAll={() => navigate('activity')} />
          </span>
          <span role="status">{unread?.total ?? 0} unread across all histories</span>
          <span>v{version || '…'}</span>
        </footer>
      </div>
      <p className="mb-visually-hidden" role="status">
        {announcement}
      </p>
      {paletteOpen && <CommandPalette commands={commands} onClose={() => setPaletteOpen(false)} />}
    </div>
  );
}

function RadioWorkspace({
  radio,
  page,
  onPage,
  initial,
  saved,
  actions,
  notificationError,
  onConnection,
  onSetup,
  onSettings,
  searchSlot,
  run,
  busy,
}: {
  radio: string;
  /** The page on screen, if one is. */
  page?: PageId;
  onPage: (p: PageId) => void;
  initial?: Radio;
  saved: Profile[];
  actions: RadioActions;
  notificationError?: string;
  /** Opens the connection settings of this radio. */
  onConnection: () => void;
  onSetup: () => void;
  onSettings: (tab: SettingsTab) => void;
  /** The place in the page header for the settings search. */
  searchSlot: HTMLElement | null;
  run: Run;
  busy: boolean;
}) {
  const [state, setState] = useState<State>(),
    [logs, setLogs] = useState<Log[]>([]),
    [pollError, setPollError] = useState(''),
    [nodesTab, setNodesTab] = useState<NodesTab>('nodes'),
    [remoteNode, setRemoteNode] = useState(''),
    [writeTo, setWriteTo] = useState<{ conversation?: string }>();
  const cursor = useRef(0),
    requestId = useRef(0),
    mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const poll = useCallback(async () => {
    const id = ++requestId.current;
    try {
      const s = await api<State>('state?after=' + cursor.current, radio);
      if (!mounted.current || id !== requestId.current) return;
      cursor.current = s.cursor;
      setState(s);
      setLogs((old) => [...old, ...(s.events ?? [])].slice(-1000));
      setPollError('');
    } catch (e) {
      if (mounted.current && id === requestId.current) setPollError(message(e));
    }
  }, [radio]);
  usePoll(poll, 600);
  const current = state?.spec?.protocol || initial?.spec.protocol || 'raw';
  const go = (to: Destination) => {
    if (to.page === 'configuration' && to.path) openSetting(radio, to.path, to.tabOnly);
    if (to.page === 'messages' && to.write) setWriteTo({ ...to.write });
    if (to.page === 'nodes') setNodesTab(to.tab);
    if (to.page === 'settings') onSettings(to.tab);
    else onPage(to.page);
  };
  const connected = !!state?.connected,
    historyError = state?.historyError || state?.meshcore?.historyError;
  return (
    <>
      {pollError && (
        <Banner variant="error" title="MeshBridge could not read what this radio is doing">
          <TechnicalDetails>{pollError}</TechnicalDetails>
        </Banner>
      )}
      {historyError && (
        <Banner variant="warning" title="Some messages were not saved to the history">
          <TechnicalDetails>{historyError}</TechnicalDetails>
        </Banner>
      )}
      <OverviewPage
        shown={page === 'overview'}
        radio={initial}
        state={state}
        saved={saved}
        actions={actions}
        notificationError={notificationError}
        onSettings={onConnection}
        onSetup={onSetup}
        onGo={go}
      />
      <DiagnosticsPage
        radio={radio}
        protocol={current}
        state={state}
        shown={page === 'diagnostics'}
        console={
          <Console
            radio={radio}
            logs={logs}
            clear={() => setLogs([])}
            enabled={connected && current === 'raw'}
            run={run}
            busy={busy}
          />
        }
      />
      <MessagesPage
        shown={page === 'messages'}
        radio={radio}
        state={state}
        writeTo={writeTo}
        onRadios={() => onPage('radios')}
      />
      <div hidden={page !== 'configuration'}>
        <ConfigurationPage radio={radio} state={state} protocol={current} searchSlot={searchSlot} />
      </div>
      <div hidden={page !== 'maintenance'}>
        <MaintenancePage
          key={current}
          radio={radio}
          protocol={current}
          ready={!!state?.ready}
          maxChannels={state?.meshcore?.device.maxChannels ?? 0}
        />
      </div>
      <div hidden={page !== 'remote'}>
        <RemotePage
          radio={radio}
          protocol={current}
          core={current === 'meshcore' && state?.ready ? state.meshcore : undefined}
          selected={remoteNode}
          onSelect={setRemoteNode}
          onContacts={() => {
            setNodesTab('contacts');
            onPage('nodes');
          }}
        />
      </div>
      <NodesPage
        shown={page === 'nodes'}
        radio={radio}
        state={state}
        tab={nodesTab}
        onTab={setNodesTab}
        onAdminister={(key) => {
          setRemoteNode(key);
          onPage('remote');
        }}
        onWrite={(conversation) => {
          setWriteTo({ conversation });
          onPage('messages');
        }}
      />
    </>
  );
}

/** Bootstrap: preferences first (theme), then the app. A preferences problem is shown, never fatal. */
async function start() {
  const root = document.getElementById('root');
  if (!root) throw Error('Missing desktop root');
  const { preferences, error } = await loadPreferences();
  applyTheme(preferences.theme ?? 'system');
  createRoot(root).render(<App startupError={error} />);
}
void start();
