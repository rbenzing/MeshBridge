import React, { useCallback, useState } from 'react';
import { api } from '../../bridge/api';
import type { Contact, RemoteCapabilities, RemoteSession, RemoteTelemetry } from '../../bridge/types';
import { maxRemotePasswordBytes, utf8Bytes } from '../../config/validate';
import type { useLongOp } from '../../ui';
import { Banner } from '../../ui/Banner';
import { Button } from '../../ui/Button';
import { FactList } from '../../ui/FactList';
import { Field } from '../../ui/Field';
import { InfoButton } from '../../ui/InfoButton';
import { Panel } from '../../ui/Panel';
import { SecretField } from '../../ui/SecretField';
import { Tabs, tabPanelProps } from '../../ui/Tabs';
import { ActionStatus, waitReason } from '../ActionStatus';
import { statusReadings } from '../format';
import { contactName, roleName } from '../nodes/contacts';
import { readAt } from '../ReadingPanel';
import { TelemetryFacts } from '../TelemetryFacts';
import { useReading } from '../useReading';
import { accessLabels, plainReason } from './labels';
import { RemoteAccess } from './RemoteAccess';
import { RemoteSettings } from './RemoteSettings';

export type RemoteOp = ReturnType<typeof useLongOp>;
/** What the tabs of one node share: whom to ask, the running request and where results are told. */
export type RemoteTarget = {
  radio: string;
  name: string;
  /** Identifies this radio and the node in every request. */
  body: { identity: string; key: string };
  op: RemoteOp;
  onResult: (text: string) => void;
};

const tabs = [
  { id: 'status', label: 'Status' },
  { id: 'telemetry', label: 'Telemetry' },
  { id: 'settings', label: 'Settings' },
  { id: 'access', label: 'Access' },
];
type Read<T> = { value: T; at: Date };

/** One remote node: log in, then read or change it. Every request goes over the air only when a button is pressed. */
export function RemoteNode({
  radio,
  identity,
  node,
  op,
  onSessionChange,
}: {
  radio: string;
  identity: string;
  node: Contact;
  op: RemoteOp;
  onSessionChange: () => Promise<void>;
}) {
  const { key } = node,
    name = contactName(node),
    body = { identity, key };
  const caps = useReading(
    useCallback(
      () => api<RemoteCapabilities>('meshcore/remote/capabilities?key=' + encodeURIComponent(key), radio),
      [radio, key],
    ),
  );
  const [tab, setTab] = useState('status'),
    [result, setResult] = useState(''),
    [status, setStatus] = useState<Read<Record<string, unknown>>>(),
    [telemetry, setTelemetry] = useState<Read<RemoteTelemetry>>();
  const can = caps.value,
    session = can?.session,
    wait = waitReason(op);
  /** Runs a request; the result line belongs to the last one. */
  const start: RemoteOp['start'] = (label, task, ...questions) => {
    setResult('');
    return op.start(label, task, ...questions);
  };
  const target: RemoteTarget = { radio, name, body, op: { ...op, start }, onResult: setResult };
  const sessionChanged = () => Promise.all([caps.refresh(), onSessionChange()]);
  const logout = () =>
    void start(`Logging out of ${name}`, async () => {
      await api('meshcore/remote/logout', radio, body);
      setStatus(undefined);
      setTelemetry(undefined);
      setResult('Logged out.');
      await sessionChanged();
    });
  const ask = <T,>(what: 'status' | 'telemetry', put: (r: Read<T>) => void) =>
    void start(`Asking ${name} for its ${what}`, async () =>
      put({ value: await api<T>(`meshcore/remote/${what}`, radio, body), at: new Date() }),
    );
  return (
    <Panel
      title={name}
      loading={!can && !caps.error}
      meta={
        <>
          {roleName(node.role)}
          {session && ` · logged in, ${accessLabels[session.accessLevel] ?? session.accessLevel}`}
        </>
      }
      actions={
        <>
          <InfoButton label="Remote nodes">
            Requests travel over the mesh, so an answer can take up to three minutes. You can use the rest of the app
            meanwhile. Passwords are sent once and are never stored.
          </InfoButton>
          {session && (
            <Button size="sm" onClick={logout} disabledReason={wait}>
              Log out
            </Button>
          )}
        </>
      }
    >
      <div className="feature-body">
        {caps.error && (
          <Banner
            variant="error"
            inline
            title="It could not be read what this node allows"
            actions={
              <Button size="sm" onClick={() => void caps.refresh()}>
                Try again
              </Button>
            }
          >
            {caps.error}
          </Banner>
        )}
        <ActionStatus op={op} result={result} />
        {can && !session && (
          <>
            {can.login ? (
              <LoginForm target={target} onLogin={sessionChanged} />
            ) : (
              <p className="feature-note">{plainReason(can.reason ?? 'This node cannot be administered.')}</p>
            )}
          </>
        )}
        {can && session && (
          <>
            {can.reason && <p className="feature-note">{plainReason(can.reason)}</p>}
            <Tabs label={`${name} administration`} prefix="remote" tabs={tabs} selected={tab} onSelect={setTab} />
            <div {...tabPanelProps('remote', tab)} className="feature-body">
              {tab === 'status' && (
                <Answer
                  what="status"
                  read={status}
                  unavailable={can.status ? wait : 'This node does not report its status.'}
                  onAsk={() => ask('status', setStatus)}
                >
                  {(v) => <FactList columns facts={statusReadings(v)} />}
                </Answer>
              )}
              {tab === 'telemetry' && (
                <Answer
                  what="telemetry"
                  read={telemetry}
                  unavailable={can.telemetry ? wait : 'This node does not report telemetry.'}
                  onAsk={() => ask('telemetry', setTelemetry)}
                >
                  {(v) => <TelemetryFacts telemetry={v} />}
                </Answer>
              )}
              {tab === 'settings' && (
                <RemoteSettings target={target} role={can.role} locked={can.cli ? undefined : adminNeeded} />
              )}
              {tab === 'access' && (
                <RemoteAccess
                  target={target}
                  role={can.role}
                  locked={session.admin && can.cli ? undefined : adminNeeded}
                />
              )}
            </div>
          </>
        )}
      </div>
    </Panel>
  );
}
const adminNeeded = 'This needs a login with the admin password on a repeater or room server.';

/** Something the node is asked for: the button, and the last answer with its time. */
function Answer<T>({
  what,
  read,
  unavailable,
  onAsk,
  children,
}: {
  what: string;
  read?: Read<T>;
  unavailable?: string;
  onAsk: () => void;
  children: (value: T) => React.ReactNode;
}) {
  return (
    <>
      <div className="feature-actions">
        <Button icon="refresh-cw" onClick={onAsk} disabledReason={unavailable}>
          {`Ask for ${what}`}
        </Button>
        {read && <span className="feature-note">{readAt(read.at)}</span>}
      </div>
      {read && children(read.value)}
    </>
  );
}

function LoginForm({ target, onLogin }: { target: RemoteTarget; onLogin: () => Promise<unknown> }) {
  const { op, name, radio, body, onResult } = target;
  const [password, setPassword] = useState('');
  const tooLong = utf8Bytes(password) > maxRemotePasswordBytes ? 'This password is too long.' : undefined;
  // The input is cleared before the request is sent; the password is never kept, logged or shown.
  const login = () => {
    const request = { ...body, password, confirm: true };
    setPassword('');
    void op.start(`Logging in to ${name}`, async () => {
      const s = await api<RemoteSession>('meshcore/remote/login', radio, request);
      onResult(`Logged in to ${name} as ${accessLabels[s.accessLevel] ?? s.accessLevel}.`);
      await onLogin();
    });
  };
  return (
    <form
      className="feature-form"
      onSubmit={(e) => {
        e.preventDefault();
        login();
      }}
    >
      <Field
        label="Password"
        description="The admin or guest password of this node. Some nodes let guests in without one."
        error={tooLong}
      >
        {(link) => (
          <SecretField
            id={link.id}
            describedBy={link.describedBy}
            invalid={link.invalid}
            value={password}
            onChange={setPassword}
          />
        )}
      </Field>
      <div className="feature-actions">
        <Button type="submit" variant="primary" busy={!!op.pending} disabledReason={tooLong}>
          Log in
        </Button>
      </div>
    </form>
  );
}
