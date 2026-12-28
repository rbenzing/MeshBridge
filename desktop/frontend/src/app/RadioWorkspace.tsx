import React, { useCallback, useEffect, useRef, useState } from 'react';
import { api, message } from '../bridge/api';
import type { Log, Profile, Radio, State } from '../bridge/types';
import { usePoll } from '../state/usePoll';
import { ConfigurationPage } from '../config/ConfigurationPage';
import { Console } from '../features/diagnostics/Console';
import { DiagnosticsPage } from '../features/diagnostics/DiagnosticsPage';
import { MaintenancePage } from '../features/maintenance/MaintenancePage';
import { MessagesPage } from '../features/messages/MessagesPage';
import { NodesPage, type NodesTab } from '../features/nodes/NodesPage';
import { OverviewPage } from '../features/overview/OverviewPage';
import { RemotePage } from '../features/remote/RemotePage';
import type { RadioActions } from '../features/radios/useRadioActions';
import { TechnicalDetails } from '../features/TechnicalDetails';
import type { PageId } from './shell';
import { openSetting } from '../state/settingTarget';
import { Banner } from '../ui/Banner';
import type { Destination } from '../features/overview/overview';
import type { SettingsTab } from '../features/settings/tabs';

/** The pages of one radio. It exists once per selected radio and keeps what its pages are doing while they are hidden. */
export function RadioWorkspace({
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
            readOnly={
              current !== 'raw'
                ? 'This radio is used through the other pages; only a raw connection takes input here.'
                : connected
                  ? undefined
                  : 'Connect this radio first.'
            }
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
