import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { api } from '../../bridge/api';
import { nodeID } from '../../bridge/identity';
import type { ConversationList, History, Profile, Radio, State } from '../../bridge/types';
import type { ObservedNode } from '../../observe/contract';
import { useStore } from '../../state/store';
import { writesOf, writeStore } from '../../state/writes';
import { Banner } from '../../ui/Banner';
import { Button } from '../../ui/Button';
import { FactList } from '../../ui/FactList';
import { Panel } from '../../ui/Panel';
import '../features.css';
import { channelName } from '../messages/conversations';
import { useNames } from '../messages/useNames';
import { useMaps, useObserved } from '../nodes/useObservations';
import { ConnectButton } from '../radios/ConnectButton';
import { ConnectionProblem } from '../radios/ConnectionProblem';
import { RadioProgress } from '../radios/RadioProgress';
import type { RadioActions } from '../radios/useRadioActions';
import { readAt, ReadingPanel } from '../ReadingPanel';
import { TechnicalDetails } from '../TechnicalDetails';
import { FirstConnection } from './FirstConnection';
import { attention, heard, summaryRows, total, type Destination, type SummaryRow } from './overview';
import './overview.css';
import { RecentActivity } from './RecentActivity';
import { RecentMessages } from './RecentMessages';
import { StatusStrip } from './StatusStrip';
import { useReadout } from './useReadout';

export type OverviewProps = {
  radio: Radio;
  state?: State;
  saved: Profile[];
  actions: RadioActions;
  /** Why Windows did not show the last notification. */
  notificationError?: string;
  /** Opens the connection settings of this radio. */
  onSettings: () => void;
  /** Opens the guided setup for this radio. */
  onSetup: () => void;
  onGo: (to: Destination) => void;
};
type LastRead = { at: Date; rows: SummaryRow[] };

/**
 * Overview (docs/ux/03 §4.3): how the selected radio is doing and what needs a look. It changes nothing itself; every
 * entry leads to the page that does. This part only keeps the settings read last, for when the radio is away; all
 * reading is in OverviewView and stops with it.
 */
export function OverviewPage({
  shown,
  radio,
  ...props
}: Omit<OverviewProps, 'radio'> & { shown: boolean; radio?: Radio }) {
  const [last, setLast] = useState<LastRead>();
  if (!shown) return null;
  if (!radio) return <p role="status">Reading the radios…</p>;
  const { op, subject } = props.actions,
    never = !radio.spec.kind;
  const about = subject === radio.id || (never && props.saved.some((p) => p.name === subject));
  return (
    <div className="feature-page">
      {op.pending && <RadioProgress actions={props.actions} />}
      {/* A failed attempt is usually the last error of the radio too, which is shown with the rest. */}
      {op.error && about && op.error !== radio.lastError && <ConnectionProblem error={op.error} />}
      {never ? <FirstConnection {...props} /> : <OverviewView {...props} radio={radio} last={last} onRead={setLast} />}
    </div>
  );
}

function OverviewView({
  radio: r,
  state,
  actions,
  notificationError,
  onSettings,
  onGo,
  last,
  onRead,
}: Omit<OverviewProps, 'onSetup'> & { last?: LastRead; onRead: (last: LastRead) => void }) {
  const { id } = r,
    { protocol } = r.spec,
    raw = protocol === 'raw',
    online = r.connected || r.retrying,
    live = state?.ready ? state : undefined;
  const { settings, newContacts } = useReadout(id, state);
  const messages = useObserved(
    useCallback(async () => {
      const [history, list] = await Promise.all([
        api<History>('history?limit=5&current=1', id),
        api<ConversationList>('history/conversations?current=1', id),
      ]);
      return { records: history.records ?? [], conversations: list.conversations ?? [], target: list.target };
    }, [id]),
    2000,
  );
  const nodes = useObserved(
    useCallback(async () => (await api<ObservedNode[] | null>('observe/nodes?limit=4096', id)) ?? [], [id]),
    10000,
  );
  const maps = useMaps(id);
  const { names, problem, channelsRead } = useNames(id, state, messages.value?.target.identity);
  const { notices } = writesOf(
    id,
    useStore(writeStore, (s) => s),
  );

  const core = live?.meshcore,
    self = core ? core.self.key : live?.local ? nodeID(live.local) : undefined;
  const ownName = core ? core.self.name : live?.nodes?.find((n) => n.id === live.local)?.name;
  const rows = useMemo(
    () =>
      settings.value &&
      summaryRows(
        settings.value,
        ownName,
        channelsRead ? names.channels.map((c) => channelName(c.index, names)) : undefined,
      ),
    [settings.value, ownName, names, channelsRead],
  );
  const { at } = settings;
  useEffect(() => {
    if (rows && at) onRead({ at, rows });
  }, [rows, at, onRead]);

  const conversations = messages.value?.conversations ?? [];
  const items = attention({
    protocol,
    core,
    readout: settings.value,
    notices,
    conversations,
    newContacts: newContacts.value ?? 0,
    mapProblems: maps.value?.problems ?? [],
    notificationError,
  });
  const unchecked = [newContacts.error, maps.error, nodes.error, problem].filter(Boolean).join('\n');
  // "Fine" is only said when everything was looked at.
  const fine =
    !!settings.value &&
    !settings.error &&
    newContacts.value !== undefined &&
    !!maps.value &&
    !!messages.value &&
    !messages.error &&
    !unchecked &&
    !r.lastError &&
    !items.length;
  const facts = (list: SummaryRow[]) => (
    <FactList
      facts={list.map(({ label, value, to }) => ({
        label,
        value: (
          <button type="button" className="feature-link" aria-label={`${label}: ${value}`} onClick={() => onGo(to)}>
            {value}
          </button>
        ),
      }))}
    />
  );
  return (
    <>
      <div className="feature-actions">
        <ConnectButton radio={r} actions={actions} onSettings={onSettings} variant={online ? undefined : 'primary'} />
        {!raw && (
          <Button
            icon="send"
            variant={online ? 'primary' : undefined}
            onClick={() => onGo({ page: 'messages', write: {} })}
          >
            Send message
          </Button>
        )}
        <Button variant="ghost" onClick={onSettings}>
          Connection settings…
        </Button>
      </div>
      <StatusStrip
        radio={r}
        state={state}
        name={ownName}
        heard={nodes.value && heard(nodes.value, self)}
        messages={messages.value && { unread: total(conversations, 'unread'), queued: total(conversations, 'queued') }}
        onGo={onGo}
      />
      {r.lastError && (
        <ConnectionProblem
          error={r.lastError}
          retrying={r.retrying}
          actions={
            <Button size="sm" onClick={onSettings}>
              Check the connection
            </Button>
          }
        />
      )}
      {items.map(({ id: key, variant, title, text, detail, action }) => (
        <Banner
          key={key}
          variant={variant}
          title={title}
          actions={
            action && (
              <Button size="sm" onClick={() => onGo(action.to)}>
                {action.label}
              </Button>
            )
          }
        >
          {text}
          {detail && <TechnicalDetails>{detail}</TechnicalDetails>}
        </Banner>
      ))}
      {unchecked && (
        <Banner variant="warning" title="Some things could not be checked">
          <TechnicalDetails>{unchecked}</TechnicalDetails>
        </Banner>
      )}
      {fine && <Banner variant="success" title="Everything looks fine" />}
      {raw ? (
        <Banner
          variant="info"
          title="This is a raw serial console"
          actions={
            <Button size="sm" onClick={() => onGo({ page: 'diagnostics' })}>
              Open the console
            </Button>
          }
        >
          Messages, nodes and settings need Meshtastic or MeshCore as the firmware in the connection settings.
        </Banner>
      ) : (
        <div className="feature-columns">
          <div className="feature-page">
            {live ? (
              <ReadingPanel title="Key settings" reading={settings}>
                {() => rows && facts(rows)}
              </ReadingPanel>
            ) : (
              <Panel title="Key settings" meta={last && `${readAt(last.at)}, may have changed`}>
                <div className="feature-body">
                  {last ? facts(last.rows) : <p className="feature-note">Connect the radio to read its settings.</p>}
                </div>
              </Panel>
            )}
            <RecentActivity radio={id} onAll={() => onGo({ page: 'activity' })} />
          </div>
          <RecentMessages records={messages.value?.records} error={messages.error} names={names} onGo={onGo} />
        </div>
      )}
    </>
  );
}
