import React, { useState, useEffect, useRef, useCallback, FormEvent } from 'react';
import { createRoot } from 'react-dom/client';
import {
  api,
  save,
  ask,
  setUnreadTitle,
  message,
  normalizeSpec,
  nodeID,
  parseNode,
  sameTarget,
  targetText,
  nativeBLE,
  deliveryClass,
  Spec,
  State,
  Radio,
  Profile,
  Port,
  Log,
  History,
  Core,
  UnreadSummary,
} from './api';
import { Run, Field, Check, Records, Item, Status, usePoll } from './ui';
import { SettingsView } from './settings';
import { ObserveTab } from './observe-tab';
import { BleScan, BleProblemNote } from './ble';
import { loadPreferences, updatePreferences, currentPreferences, type Preferences } from './app/preferences';
import { clearIfUnchanged } from './app/composer';
import { applyTheme, type ThemePreference } from './app/theme';
import { Sidebar, PageTitle, pages, pageOf, isPageId, workspacePages, type PageId } from './app/shell';
import { RadioSwitcher } from './app/RadioSwitcher';
import { JobsStatus } from './app/JobsStatus';
import { buildCommands } from './app/commands';
import { rememberPage, pageFor, shortcutFor } from './app/navigation';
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
    [newRadio, setNewRadio] = useState(''),
    [error, setError] = useState(startupError),
    [busy, setBusy] = useState(false),
    [unread, setUnread] = useState<UnreadSummary>(),
    [notification, setNotification] = useState<Notification>();
  const [page, setPage] = useState<PageId>(() =>
    pageFor(currentPreferences().lastByRadio, 'default', isPageId, 'radios'),
  );
  const [switcherOpen, setSwitcherOpen] = useState(false),
    [paletteOpen, setPaletteOpen] = useState(false),
    [announcement, setAnnouncement] = useState('');
  const running = useRef(false),
    reloadID = useRef(0),
    restored = useRef(false),
    newRadioField = useRef<HTMLInputElement>(null);
  const reload = useCallback(async () => {
    const id = ++reloadID.current;
    try {
      const [r, p, u] = await Promise.all([
        api<Radio[]>('radios'),
        api<Profile[]>('profiles'),
        api<UnreadSummary>('history/unread'),
      ]);
      if (id !== reloadID.current) return;
      setRadios(r ?? []);
      setProfiles(p ?? []);
      setUnread(u);
    } catch (e) {
      if (id === reloadID.current) setError(message(e));
    }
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
  const navigate = useCallback(
    (p: PageId) => {
      setPage(p);
      remember((s) => ({ lastByRadio: rememberPage(s.lastByRadio, active, p) }));
    },
    [active, remember],
  );
  // Switching keeps each radio's last page (docs/ux/03 §4.1); a radio without one keeps the current page.
  const switchRadio = useCallback(
    (id: string, announce = true) => {
      const next = pageFor(currentPreferences().lastByRadio, id, isPageId, page);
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
  // The app starts on "default" (the only session that survives a restart) and moves to the remembered radio once
  // the first session list shows it still exists; a radio removed elsewhere falls back to "default".
  useEffect(() => {
    if (!radios.length) return;
    if (!restored.current) {
      restored.current = true;
      const last = currentPreferences().lastRadio;
      if (last && last !== active && radios.some((r) => r.id === last)) {
        switchRadio(last, false);
        return;
      }
    }
    if (!radios.some((r) => r.id === active)) switchRadio('default', false);
  }, [radios, active, switchRadio]);
  const addRadio = useCallback(() => {
    navigate('radios');
    requestAnimationFrame(() => newRadioField.current?.focus());
  }, [navigate]);
  const setTheme = useCallback(
    (t: ThemePreference) => {
      applyTheme(t);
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
    onTheme: setTheme,
    onNotifications: toggleNotifications,
  });
  const info = pageOf(page);
  const crumbs =
    info.group === 'workspace' ? [{ label: active, onSelect: () => navigate('radios') }, { label: info.title }] : [];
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
          <PageTitle page={page} />
          {/* Errors from any page's action stay visible whichever page is open. */}
          <p className="error" role="alert">
            {error}
          </p>
          <BleProblemNote error={error} />
          <section aria-labelledby="sessions-title" hidden={page !== 'radios'}>
            <h2 id="sessions-title">Radio sessions</h2>
            <div className="toolbar">
              <Field label="New radio ID">
                <input
                  ref={newRadioField}
                  maxLength={40}
                  placeholder="radio-2"
                  value={newRadio}
                  onChange={(e) => setNewRadio(e.target.value)}
                />
              </Field>
              <button
                disabled={busy || !newRadio.trim()}
                onClick={() =>
                  run(async () => {
                    const typed = newRadio,
                      id = typed.trim();
                    await api('radios/add', 'default', { id });
                    await reload();
                    switchRadio(id);
                    setNewRadio(clearIfUnchanged(typed));
                  })
                }
              >
                Add radio
              </button>
              <button
                disabled={busy || active === 'default'}
                onClick={() =>
                  run(async () => {
                    if (!(await ask('Remove this radio session? Local message history is retained.'))) return;
                    await api('radios/remove', active, {});
                    switchRadio('default');
                    await reload();
                  })
                }
              >
                Remove radio
              </button>
              <button disabled={busy || !notification} onClick={toggleNotifications}>
                {notification?.enabled ? 'Disable native notifications' : 'Enable native notifications'}
              </button>
            </div>
            <Status>
              {selected?.retrying ? 'Automatic reconnect active. ' : ''}
              {selected?.lastError || ''}
              {notification?.lastError ? ` Notifications: ${notification.lastError}` : ''}
            </Status>
          </section>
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
            page={page}
            initial={selected}
            profiles={profiles}
            refresh={reload}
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
            <JobsStatus />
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
  initial,
  profiles,
  refresh,
  run,
  busy,
}: {
  radio: string;
  page: PageId;
  initial?: Radio;
  profiles: Profile[];
  refresh: () => Promise<void>;
  run: Run;
  busy: boolean;
}) {
  const [spec, setSpec] = useState<Spec>(() => normalizeSpec(initial?.spec)),
    [auto, setAuto] = useState(!!initial?.auto),
    [profile, setProfile] = useState(''),
    [profileName, setProfileName] = useState(''),
    [ports, setPorts] = useState<Port[]>([]),
    [state, setState] = useState<State>(),
    [logs, setLogs] = useState<Log[]>([]),
    [pollError, setPollError] = useState('');
  const cursor = useRef(0),
    generation = useRef(0),
    requestId = useRef(0),
    mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const poll = useCallback(async () => {
    const g = generation.current,
      id = ++requestId.current;
    try {
      const s = await api<State>('state?after=' + cursor.current, radio);
      if (!mounted.current || g !== generation.current || id !== requestId.current) return;
      cursor.current = s.cursor;
      setState(s);
      setLogs((old) => [...old, ...(s.events ?? [])].slice(-1000));
      setPollError('');
    } catch (e) {
      if (mounted.current && g === generation.current && id === requestId.current) setPollError(message(e));
    }
  }, [radio]);
  usePoll(poll, 600);
  const autoKinds = ['serial', 'tcp', nativeBLE, 'simulator'];
  const kind = (v: string) => {
    setSpec((s) => ({
      ...s,
      kind: v,
      protocol: v === nativeBLE && s.protocol === 'raw' ? 'meshtastic' : s.protocol,
      address: v === s.kind ? s.address : '',
    }));
    if (!autoKinds.includes(v)) setAuto(false);
  };
  const change = (v: Partial<Spec>) => setSpec((s) => ({ ...s, ...v }));
  const current = state?.spec?.protocol || spec.protocol;
  const connected = !!state?.connected;
  const connectionLocked = connected || !!initial?.connected || !!initial?.retrying;
  const ble = spec.kind === nativeBLE;
  const [scanning, setScanning] = useState(false);
  const loadProfile = (name: string) => {
    setProfile(name);
    const p = profiles.find((x) => x.name === name);
    if (p) {
      setSpec(normalizeSpec(p.spec));
      setAuto(p.auto && autoKinds.includes(p.spec.kind));
      setProfileName(name);
    }
  };
  const connect = () =>
    run(async () => {
      await api('connect', radio, { ...spec, auto });
      generation.current++;
      cursor.current = 0;
      setLogs([]);
      await poll();
      await refresh();
    });
  return (
    <>
      <section aria-labelledby="connection-title" hidden={page !== 'radios'}>
        <h2 id="connection-title">Connection &amp; profiles</h2>
        <div className="toolbar">
          <Field label="Saved profile">
            <select value={profile} disabled={busy || connectionLocked} onChange={(e) => loadProfile(e.target.value)}>
              <option value="">Select profile</option>
              {profiles.map((p) => (
                <option key={p.name}>{p.name}</option>
              ))}
            </select>
          </Field>
          <Field label="Profile name">
            <input maxLength={40} value={profileName} onChange={(e) => setProfileName(e.target.value)} />
          </Field>
          <button
            disabled={busy || !profileName.trim()}
            onClick={() =>
              run(async () => {
                const name = profileName.trim();
                await api('profiles/save', 'default', { name, spec, auto });
                await refresh();
                setProfile(name);
              })
            }
          >
            Save profile
          </button>
          <button
            disabled={busy || !profile}
            onClick={() =>
              run(async () => {
                if (!(await ask(`Delete the saved profile "${profile}"?`))) return;
                await api('profiles/delete', 'default', { name: profile });
                setProfile('');
                await refresh();
              })
            }
          >
            Delete profile
          </button>
        </div>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            connect();
          }}
        >
          <Field label="Transport">
            <select value={spec.kind} disabled={busy || connectionLocked} onChange={(e) => kind(e.target.value)}>
              <option value="simulator">Simulator</option>
              <option value="serial">USB / COM</option>
              <option value="tcp">TCP</option>
              <option value={nativeBLE}>Bluetooth (native)</option>
            </select>
          </Field>
          <Field label={ble ? 'Bluetooth address (identifier)' : 'Address'}>
            <input
              value={spec.address}
              list={ble ? undefined : 'ports'}
              disabled={busy || connectionLocked}
              onChange={(e) => change({ address: e.target.value })}
              placeholder={
                ble
                  ? 'Select a scan result'
                  : spec.kind === 'simulator'
                    ? 'Optional name: keeps settings across reconnects'
                    : 'COM5 or host:4403'
              }
            />
            <datalist id="ports">
              {ports.map((p) => (
                <option key={p.address} value={p.address}>
                  {p.name}
                  {p.vid ? ` [${p.vid}:${p.pid}]` : ''}
                </option>
              ))}
            </datalist>
          </Field>
          <Field label={ble ? 'Firmware' : 'Protocol'}>
            <select
              value={spec.protocol}
              disabled={busy || connectionLocked}
              onChange={(e) => change({ protocol: e.target.value as Spec['protocol'] })}
            >
              {!ble && <option value="raw">Raw console</option>}
              <option value="meshtastic">Meshtastic</option>
              <option value="meshcore">MeshCore companion</option>
            </select>
          </Field>
          {!ble && (
            <Field label="Baud">
              <select
                value={spec.baud}
                disabled={busy || connectionLocked || spec.kind !== 'serial'}
                onChange={(e) => change({ baud: Number(e.target.value) })}
              >
                {[9600, 19200, 38400, 57600, 115200, 230400].map((v) => (
                  <option key={v} value={v}>
                    {v}
                  </option>
                ))}
              </select>
            </Field>
          )}
          <Check
            label="Auto reconnect"
            value={auto}
            onChange={setAuto}
            disabled={busy || connectionLocked || !autoKinds.includes(spec.kind)}
          />
          {!ble && (
            <button
              type="button"
              disabled={busy || connectionLocked}
              onClick={() =>
                run(async () => {
                  const p = await api<Port[]>('devices', radio);
                  setPorts(p ?? []);
                  kind('serial');
                  if (p?.length === 1) change({ address: p[0].address });
                  if (!p?.length) throw Error('No serial ports found');
                })
              }
            >
              Scan ports
            </button>
          )}
          <button disabled={busy || connectionLocked || (ble && (scanning || !spec.address))}>Connect</button>
          <button
            type="button"
            disabled={busy}
            onClick={() =>
              run(async () => {
                await api('disconnect', radio, {});
                await poll();
                await refresh();
              })
            }
          >
            Disconnect
          </button>
        </form>
        {ble && !connectionLocked && (
          <BleScan
            selected={spec.address}
            onSelect={(r) => change({ address: r.address, protocol: r.protocol })}
            onRunning={setScanning}
            run={run}
            busy={busy}
            disabled={connectionLocked}
          />
        )}
        {ble && (
          <p className="muted">
            Pair PIN-protected radios in Windows Settings › Bluetooth &amp; devices first. The Bluetooth address only
            identifies the radio; it does not prove the radio’s identity. Saved profiles can store this endpoint.
          </p>
        )}
        <Status>
          {state?.connected
            ? `Connected via ${state.spec.kind === nativeBLE ? 'native Bluetooth' : state.spec.kind} · ${current}`
            : 'Disconnected'}{' '}
          {initial?.lastError || ''}
        </Status>
        <BleProblemNote error={initial?.lastError} />
        <p className="error" role="alert">
          {pollError || state?.historyError || state?.meshcore?.historyError || ''}
        </p>
      </section>
      <div hidden={page !== 'diagnostics'}>
        <Console
          radio={radio}
          logs={logs}
          clear={() => setLogs([])}
          enabled={connected && current === 'raw'}
          run={run}
          busy={busy}
        />
      </div>
      <div className="page-columns" hidden={page !== 'messages'}>
        <div>
          {current === 'meshtastic' && state ? (
            <MeshChat radio={radio} state={state} run={run} busy={busy} />
          ) : current === 'meshcore' && state?.meshcore ? (
            <CoreChat radio={radio} core={state.meshcore} run={run} busy={busy} />
          ) : (
            <section>
              <h2>Live chat</h2>
              <p>Connect a supported mesh protocol to view messages and nodes.</p>
            </section>
          )}
        </div>
        <div>
          <HistoryView radio={radio} run={run} busy={busy} />
        </div>
      </div>
      <div hidden={page !== 'configuration'}>
        <SettingsView radio={radio} state={state} protocol={current} run={run} busy={busy} />
      </div>
      {page === 'nodes' && (
        <ObserveTab
          radio={radio}
          local={state?.local}
          coreKey={state?.meshcore?.self?.key}
          protocol={state?.spec?.protocol}
        />
      )}
    </>
  );
}

function Console({
  radio,
  logs,
  clear,
  enabled,
  run,
  busy,
}: {
  radio: string;
  logs: Log[];
  clear: () => void;
  enabled: boolean;
  run: Run;
  busy: boolean;
}) {
  const [hex, setHex] = useState(false),
    [hexSend, setHexSend] = useState(false),
    [newline, setNewline] = useState(false),
    [text, setText] = useState(''),
    [status, setStatus] = useState('');
  const ref = useRef<HTMLPreElement>(null);
  const output = logs.map((l) => `${l.time} [${l.kind.toUpperCase()}] ${hex && l.hex ? l.hex : l.text}`).join('\n');
  useEffect(() => {
    if (ref.current) ref.current.scrollTop = ref.current.scrollHeight;
  }, [output]);
  return (
    <section aria-labelledby="console-title">
      <h2 id="console-title">Raw console</h2>
      <div className="toolbar">
        <Check label="Hex view" value={hex} onChange={setHex} />
        <button onClick={clear}>Clear view</button>
        <button
          disabled={busy}
          onClick={() =>
            run(async () => {
              setStatus('');
              setStatus((await save('console', output)) ? 'Console log exported' : 'Export cancelled');
            })
          }
        >
          Export log
        </button>
      </div>
      <Status>{status}</Status>
      <pre ref={ref} tabIndex={0} role="log" aria-label="Radio console">
        {output}
      </pre>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          const sent = text;
          run(async () => {
            await api('send', radio, { text: sent + (newline ? (hexSend ? ' 0a' : '\n') : ''), hex: hexSend });
            setText(clearIfUnchanged(sent));
          });
        }}
      >
        <Field label="Input">
          <textarea rows={3} maxLength={4096} value={text} onChange={(e) => setText(e.target.value)} />
        </Field>
        <Check label="Hex input" value={hexSend} onChange={setHexSend} />
        <Check label="Append LF" value={newline} onChange={setNewline} />
        <button disabled={busy || !enabled}>Send</button>
      </form>
    </section>
  );
}

function MeshChat({ radio, state, run, busy }: { radio: string; state: State; run: Run; busy: boolean }) {
  const [to, setTo] = useState('ffffffff'),
    [channel, setChannel] = useState(0),
    [text, setText] = useState('');
  return (
    <section aria-labelledby="mesh-title">
      <h2 id="mesh-title">Meshtastic chat</h2>
      <Status>
        {state.ready ? 'Synchronized' : 'Not synchronized'} · Local {nodeID(state.local)} · {state.configRecords}{' '}
        configuration records received
      </Status>
      <Records label="Messages">
        {(state.messages ?? []).map((m, i) => (
          <Item key={i}>
            {m.outgoing ? 'Sent' : 'Received'} {nodeID(m.from)} → {nodeID(m.to)} ·{' '}
            <span className={deliveryClass(m.status)}>{m.status}</span> · ch {m.channel}
            <p>{m.text}</p>
          </Item>
        ))}
      </Records>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          const sent = text;
          run(async () => {
            await api('chat', radio, { to: parseNode(to), channel, text: sent });
            setText(clearIfUnchanged(sent));
          });
        }}
      >
        <Field label="Destination">
          <input value={to} placeholder="Node ID in hex" onChange={(e) => setTo(e.target.value)} />
        </Field>
        <Field label="Channel">
          <input type="number" min={0} max={7} value={channel} onChange={(e) => setChannel(Number(e.target.value))} />
        </Field>
        <Field label="Message">
          <input maxLength={200} required value={text} onChange={(e) => setText(e.target.value)} />
        </Field>
        <button disabled={busy || !state.ready || !state.connected}>Send</button>
      </form>
      <h2>Known nodes</h2>
      <Records label="Known nodes">
        {(state.nodes ?? []).map((n) => (
          <Item key={n.id}>
            {nodeID(n.id)} {n.name || n.short}
            {n.snr != null && ` · SNR ${n.snr.toFixed(1)}`}
            {n.lat != null && n.lon != null && ` · ${n.lat.toFixed(5)}, ${n.lon.toFixed(5)}`}
            {n.metrics?.battery != null &&
              ` · Battery ${n.metrics.battery > 100 ? 'external power' : n.metrics.battery + '%'}`}
            {n.metrics?.voltage != null && ` · ${n.metrics.voltage.toFixed(2)} V`}
            {n.metrics?.channelUtil != null && ` · Util ${n.metrics.channelUtil.toFixed(1)}%`}
          </Item>
        ))}
      </Records>
    </section>
  );
}

function CoreChat({ radio, core, run, busy }: { radio: string; core: Core; run: Run; busy: boolean }) {
  const [direct, setDirect] = useState(false),
    [peer, setPeer] = useState(''),
    [channel, setChannel] = useState(0),
    [text, setText] = useState('');
  const contacts = core.contacts ?? [];
  const selected = contacts.some((c) => c.key === peer) ? peer : contacts[0]?.key || '';
  return (
    <section aria-labelledby="core-title">
      <h2 id="core-title">MeshCore companion</h2>
      <Status>
        {core.ready ? 'Synchronized' : core.connected ? 'Synchronizing' : 'Disconnected'}
        {core.error ? ` · ${core.error}` : ''}
      </Status>
      <p>
        {core.device.model} {core.device.firmware} · {core.self.name} · {core.self.frequency} MHz · SF {core.self.sf} ·{' '}
        {core.batteryMV ? `${core.batteryMV} mV` : 'Battery pending'}
      </p>
      <Records label="MeshCore messages">
        {(core.messages ?? []).map((m, i) => (
          <Item key={i}>
            {m.outgoing ? 'Sent' : 'Received'} · {m.peer || `Channel ${m.channel}`} ·{' '}
            <span className={deliveryClass(m.status)}>{m.status}</span>
            {m.snr != null && ` · SNR ${m.snr}`}
            <p>{m.text}</p>
          </Item>
        ))}
      </Records>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          const sent = text;
          run(async () => {
            await api('meshcore/chat', radio, {
              peer: direct ? selected : '',
              channel: direct ? null : channel,
              text: sent,
            });
            setText(clearIfUnchanged(sent));
          });
        }}
      >
        <Check label="Direct contact" value={direct} onChange={setDirect} />
        {direct ? (
          <Field label="Contact">
            <select value={selected} onChange={(e) => setPeer(e.target.value)}>
              {contacts.map((c) => (
                <option key={c.key} value={c.key}>
                  {c.name || 'Unnamed'} · {c.key.slice(0, 12)}
                </option>
              ))}
            </select>
          </Field>
        ) : (
          <Field label="Channel">
            <input
              type="number"
              min={0}
              max={Math.max(0, core.device.maxChannels - 1)}
              value={channel}
              onChange={(e) => setChannel(Number(e.target.value))}
            />
          </Field>
        )}
        <Field label="Message">
          <input maxLength={133} required value={text} onChange={(e) => setText(e.target.value)} />
        </Field>
        <button disabled={busy || !core.ready || (direct && !selected)}>Send</button>
      </form>
      <h2>Contacts</h2>
      <Records label="Contacts">
        {contacts.map((c) => (
          <Item key={c.key}>
            {c.name || 'Unnamed'} · {c.key} · role {c.role}
            {c.lat != null && c.lon != null && ` · ${c.lat.toFixed(5)}, ${c.lon.toFixed(5)}`}
          </Item>
        ))}
      </Records>
    </section>
  );
}

function HistoryView({ radio, run, busy }: { radio: string; run: Run; busy: boolean }) {
  const [data, setData] = useState<History>(),
    [q, setQ] = useState(''),
    [conversation, setConversation] = useState(''),
    [current, setCurrent] = useState(true),
    [before, setBefore] = useState(0),
    [revision, setRevision] = useState(0),
    [direct, setDirect] = useState(false),
    [peer, setPeer] = useState(''),
    [channel, setChannel] = useState(0),
    [text, setText] = useState(''),
    [error, setError] = useState(''),
    [formError, setFormError] = useState(''),
    [status, setStatus] = useState('');
  const mounted = useRef(true),
    epoch = useRef(0);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const poll = useCallback(async () => {
    const g = ++epoch.current;
    try {
      const p = new URLSearchParams({ q, conversation, current: current ? '1' : '0', limit: '100' });
      if (before) p.set('before', String(before));
      const d = await api<History>('history?' + p, radio);
      if (mounted.current && g === epoch.current) {
        setData(d);
        setError('');
      }
    } catch (e) {
      if (mounted.current && g === epoch.current) {
        setData(undefined);
        setError(message(e));
      }
    }
  }, [q, conversation, current, before, radio, revision]);
  usePoll(poll, 1500);
  const action = (path: string, body: unknown, prompt = '', queued?: string) =>
    run(async () => {
      if (prompt && !(await ask(prompt))) return;
      epoch.current++;
      await api('history/' + path, radio, body);
      epoch.current++;
      if (queued !== undefined) {
        setText(clearIfUnchanged(queued));
        setFormError('');
      }
      setBefore(0);
      setRevision((v) => v + 1);
    });
  const target = data?.target,
    core = target?.protocol === 'meshcore';
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!target?.identity) return;
    try {
      const to = target.protocol === 'meshtastic' ? (direct ? parseNode(peer) : 0xffffffff) : 0;
      action(
        'queue',
        { target, to, peer: direct && core ? peer.trim() : '', channel: direct && core ? null : channel, text },
        '',
        text,
      );
    } catch (e) {
      setFormError(message(e));
    }
  };
  const reset = (f: () => void) => {
    epoch.current++;
    f();
    setBefore(0);
  };
  return (
    <section aria-labelledby="history-title">
      <h2 id="history-title">Persistent chat &amp; outbox</h2>
      <Status>
        {targetText(target)} · {data?.ready ? 'connected and synchronized' : 'offline / not synchronized'}
      </Status>
      <p className="error" role="alert">
        {error}
      </p>
      {/* Composer validation errors persist (and are announced) until the user edits the composer or a send succeeds. */}
      <form onSubmit={submit} onInput={() => setFormError('')} onChange={() => setFormError('')}>
        <Check label="Direct message" value={direct} onChange={setDirect} />
        {direct && (
          <Field label="Node ID or full contact key">
            <input maxLength={64} value={peer} onChange={(e) => setPeer(e.target.value)} />
          </Field>
        )}
        {!(direct && core) && (
          <Field label="Channel">
            <input
              type="number"
              min={0}
              max={core ? 255 : 7}
              value={channel}
              onChange={(e) => setChannel(Number(e.target.value))}
            />
          </Field>
        )}
        <Field label="Message">
          <input required maxLength={core ? 133 : 200} value={text} onChange={(e) => setText(e.target.value)} />
        </Field>
        <button disabled={busy || !target?.identity || !target?.network}>Save to outbox</button>
      </form>
      <p className="error" role="alert">
        {formError}
      </p>
      <p className="muted">
        Outbox entries never transmit automatically. Reconnect to the recorded radio, verify its channel settings, then
        release an entry explicitly. Native notifications are opt-in and contain no message text.
      </p>
      <div className="toolbar">
        <Field label="Search">
          <input
            type="search"
            maxLength={200}
            placeholder="Text or delivery state"
            value={q}
            onChange={(e) => {
              const v = e.target.value;
              reset(() => setQ(v));
            }}
          />
        </Field>
        <Field label="Conversation">
          <select
            value={conversation}
            onChange={(e) => {
              const v = e.target.value;
              reset(() => setConversation(v));
            }}
          >
            <option value="">All conversations</option>
            {(data?.conversations ?? []).map((c) => (
              <option key={c} value={c}>
                {c}
              </option>
            ))}
          </select>
        </Field>
        <Check label="Current radio identity only" value={current} onChange={(v) => reset(() => setCurrent(v))} />
        <button
          disabled={busy || !data}
          onClick={() => action('read', { ids: (data?.records ?? []).filter((r) => r.unread).map((r) => r.id) })}
        >
          Mark page read
        </button>
        <button
          disabled={busy || !data}
          onClick={() =>
            run(async () => {
              setStatus('');
              setStatus(
                (await save('history', JSON.stringify(data?.records ?? [], null, 2)))
                  ? 'History page exported'
                  : 'Export cancelled',
              );
            })
          }
        >
          Export page JSON
        </button>
      </div>
      <Status>
        {data?.unread ?? 0} unread in this radio session · {data?.records?.length ?? 0} records on page
        {status ? ` · ${status}` : ''}
      </Status>
      <Records label="Saved messages">
        {(data?.records ?? []).map((m) => (
          <Item key={m.id}>
            <div className="history-meta">
              {new Date(m.created).toLocaleString()} · {m.outgoing ? 'Outgoing' : 'Incoming'}
              {m.unread && ' · UNREAD'} · {m.conversation}
              {!m.outgoing && m.sender ? ` · from ${m.sender}` : ''} ·{' '}
              <span className={deliveryClass(m.status)}>{m.status}</span>
            </div>
            <small>{targetText(m.target)}</small>
            <p>{m.text}</p>
            {m.status === 'queued' && (
              <button
                disabled={busy || !data?.ready || !target || !sameTarget(target, m.target)}
                onClick={() =>
                  action(
                    'dispatch',
                    { id: m.id },
                    'Transmit this queued message using the recorded radio? Verify its current channel settings first.',
                  )
                }
              >
                Release to radio
              </button>
            )}
            {!['dispatching', 'submitting'].includes(m.status) && (
              <button
                disabled={busy}
                onClick={() =>
                  action('delete', { id: m.id }, 'Delete this local record? This cannot retract a transmitted message.')
                }
              >
                {m.status === 'queued' ? 'Cancel draft' : 'Delete local record'}
              </button>
            )}
          </Item>
        ))}
      </Records>
      <div className="toolbar">
        <button disabled={!before} onClick={() => reset(() => {})}>
          Latest
        </button>
        <button
          disabled={!data?.next}
          onClick={() => {
            epoch.current++;
            setBefore(data?.next ?? 0);
          }}
        >
          Older
        </button>
      </div>
    </section>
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
